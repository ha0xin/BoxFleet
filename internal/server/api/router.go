package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/rs/zerolog"

	"github.com/haoxin/boxfleet/internal/model"
	"github.com/haoxin/boxfleet/internal/server/db"
	"github.com/haoxin/boxfleet/internal/server/install"
	"github.com/haoxin/boxfleet/internal/server/render"
	"github.com/haoxin/boxfleet/internal/server/webui"
)

// Node report bodies are bounded so a node token cannot exhaust server memory.
// Apply results and heartbeats are fixed-shape and tiny; journal and traffic
// reports are the only legitimately large payloads (the agent caps a journal
// batch at 100 entries / 256 KiB of message content, so 1 MiB leaves room for
// JSON framing and escaping).
// Connection reports are the largest legitimate node payload and get their own
// bound: RecordConnectionReport accepts at most 2000 aggregation buckets, and a
// fully populated bucket (IPv6 source, long hostname, chain, both window
// bounds) serialises to roughly 600 bytes, so the largest batch the server will
// act on is about 1.2 MiB. 2 MiB admits that with framing headroom and rejects
// anything a conforming agent would never send.
const (
	maxNodeReportBytes           = 64 * 1024
	maxNodeBulkReportBytes       = 1024 * 1024
	maxNodeConnectionReportBytes = 2 * 1024 * 1024
)

type Options struct {
	Logger             *zerolog.Logger
	ClientIPSource     string
	TrustedProxyCIDRs  []string
	MaintenanceContext context.Context
	DB                 *db.DB
	ArtifactDir        string
	FaviconCacheDir    string
	AdminToken         string
	AdminPathToken     string
	AllowInsecureAdmin bool
	Version            string
	NodeRelease        string
	AgentVersion       string
	Repo               string
	SingBoxVersion     string
}

func NewRouter(options Options) http.Handler {
	router := chi.NewRouter()
	adminPrefix := adminRoutePrefix(options.AdminPathToken)
	router.Use(middleware.Recoverer)
	if options.Logger != nil {
		router.Use(requestLogMiddleware(options.Logger, adminPrefix))
	}
	router.Use(middleware.Compress(5))
	operationNotifier := newNodeOperationNotifier()
	updateCatalog := newUpdateCatalog(options)
	updateCampaigns := newUpdateCampaignController(options.DB, operationNotifier)
	favicons := newFaviconCache(options.FaviconCacheDir)
	adminAuth := newAdminAuthenticator(options.AdminToken, options.AllowInsecureAdmin)
	var shutdownDone <-chan struct{}
	if options.MaintenanceContext != nil {
		shutdownDone = options.MaintenanceContext.Done()
		go updateCampaigns.run(options.MaintenanceContext)
	}
	router.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintln(w, "ok")
	})
	router.Get("/install.sh", installScriptHandler(options))
	router.Get("/sub/{token}/mihomo.yaml", subscriptionMihomoProfileHandler(options.DB))
	router.Get("/api/node/config", nodeConfigHandler(options.DB))
	router.Post("/api/node/apply-result", nodeApplyResultHandler(options.DB))
	router.With(nodeClientIPMiddleware(options)).Post("/api/node/heartbeat", nodeHeartbeatHandler(options.DB, options.ClientIPSource))
	router.Get("/api/node/network-snapshot", nodeNetworkSnapshotHandler(options.DB))
	router.Post("/api/node/network-snapshot", nodeNetworkSnapshotHandler(options.DB))
	router.Post("/api/node/traffic", nodeTrafficHandler(options.DB))
	router.Post("/api/node/metrics", nodeMetricsHandler(options.DB))
	router.Post("/api/node/connections", nodeConnectionEventsHandler(options.DB))
	router.Post("/api/node/logs", nodeLegacyLogsHandler(options.DB))
	router.Post("/api/node/system-logs", nodeLegacyLogsHandler(options.DB))
	router.Post("/api/node/operations/claim", nodeOperationClaimHandler(options.DB, operationNotifier, shutdownDone))
	router.Post("/api/node/operations/{operation}/lease", nodeOperationLeaseHandler(options.DB))
	router.Post("/api/node/operations/{operation}/events", nodeOperationEventHandler(options.DB, updateCampaigns))
	router.Route(adminPrefix+"/api/admin/auth", func(r chi.Router) {
		r.Use(adminSecurityHeadersMiddleware)
		r.Get("/session", adminAuthSessionHandler(adminAuth))
		r.Post("/login", adminAuthLoginHandler(adminAuth))
		r.Post("/logout", adminAuthLogoutHandler())
	})
	router.Route(adminPrefix+"/api/admin", func(r chi.Router) {
		r.Use(adminSecurityHeadersMiddleware)
		r.Use(adminAuth.middleware())
		r.Get("/overview", adminOverviewHandler(options.DB, options))
		r.Get("/release", adminReleaseHandler(options, updateCatalog))
		r.Get("/config/changes", adminConfigChangesHandler(options.DB))
		r.Post("/config/publish", adminPublishChangedConfigsHandler(options.DB))
		r.Get("/proxies", adminProxiesHandler(options.DB))
		r.Get("/deletion-impact", adminDeletionImpactHandler(options.DB))
		r.Get("/paths", adminPathsHandler(options.DB))
		r.Get("/path-groups", adminPathGroupsHandler(options.DB))
		r.Get("/path-groups/{group}/history", adminPathGroupHistoryHandler(options.DB))
		r.Post("/path-groups/preview", adminPathGroupChangeHandler(options.DB, true))
		r.Post("/path-groups/changes", adminPathGroupChangeHandler(options.DB, false))
		r.Post("/paths", adminCreatePathHandler(options.DB))
		r.Patch("/paths/{path}", adminUpdatePathHandler(options.DB))
		r.Delete("/paths/{path}", adminDeletePathHandler(options.DB))
		r.Get("/nodes", adminNodesHandler(options.DB))
		r.Post("/nodes", adminCreateNodeHandler(options.DB))
		r.Post("/nodes/bootstrap", adminCreateNodeBootstrapHandler(options.DB))
		r.Get("/nodes/{node}", adminNodeHandler(options.DB))
		r.Get("/nodes/{node}/addresses", adminNodeAddressesHandler(options.DB))
		r.Get("/nodes/{node}/metrics", adminNodeMetricsHandler(options.DB))
		r.Post("/nodes/{node}/traffic-provider/sync", adminSyncNodeTrafficProviderHandler(options.DB))
		r.Patch("/nodes/{node}", adminUpdateNodeHandler(options.DB))
		r.Delete("/nodes/{node}", adminDeleteNodeHandler(options.DB))
		r.Post("/nodes/{node}/restore", adminRestoreNodeHandler(options.DB))
		r.Post("/nodes/{node}/reenroll", adminReenrollNodeHandler(options.DB))
		r.Get("/nodes/{node}/status", adminNodeStatusHandler(options.DB))
		r.Post("/nodes/{node}/operations", adminCreateNodeOperationHandler(options.DB, operationNotifier))
		r.Post("/nodes/{node}/updates", adminCreateNodeUpdateHandler(options.DB, operationNotifier, updateCatalog))
		r.Post("/node-updates/bulk", adminCreateUpdateCampaignHandler(options.DB, updateCatalog, updateCampaigns))
		r.Get("/node-update-campaigns/current", adminCurrentUpdateCampaignHandler(options.DB, updateCampaigns))
		r.Get("/node-update-campaigns/{campaign}", adminUpdateCampaignHandler(updateCampaigns))
		r.Post("/node-update-campaigns/{campaign}/resume", adminResumeUpdateCampaignHandler(options.DB, updateCampaigns))
		r.Post("/node-update-campaigns/{campaign}/cancel", adminCancelUpdateCampaignHandler(options.DB, updateCampaigns))
		r.Get("/nodes/{node}/operations", adminListNodeOperationsHandler(options.DB))
		r.Get("/nodes/{node}/operations/current", adminCurrentNodeOperationHandler(options.DB))
		r.Get("/nodes/{node}/operations/{operation}", adminNodeOperationDetailHandler(options.DB))
		r.Post("/nodes/{node}/operations/{operation}/cancel", adminCancelNodeOperationHandler(options.DB, operationNotifier))
		r.Get("/nodes/{node}/proxies", adminNodeProxiesHandler(options.DB))
		r.Post("/nodes/{node}/proxies", adminCreateProxyHandler(options.DB))
		r.Patch("/nodes/{node}/proxies/{proxy}", adminUpdateProxyHandler(options.DB))
		r.Delete("/nodes/{node}/proxies/{proxy}", adminDeleteProxyHandler(options.DB))
		r.Post("/nodes/{node}/proxies/{proxy}/restore", adminRestoreProxyHandler(options.DB))
		r.Get("/nodes/{node}/config/render", adminRenderConfigHandler(options.DB))
		r.Get("/users", adminUsersHandler(options.DB))
		r.Post("/users", adminCreateUserHandler(options.DB))
		r.Get("/users/{user}", adminUserHandler(options.DB))
		r.Patch("/users/{user}", adminUpdateUserHandler(options.DB))
		r.Delete("/users/{user}", adminDeleteUserHandler(options.DB))
		r.Post("/users/{user}/restore", adminRestoreUserHandler(options.DB))
		r.Post("/users/{user}/credentials/rotate", adminRotateUserCredentialsHandler(options.DB))
		r.Get("/users/{user}/proxies", adminUserProxiesHandler(options.DB))
		r.Post("/users/{user}/proxies", adminIssueUserProxyCredentialHandler(options.DB))
		r.Delete("/users/{user}/proxies/{node}/{proxy}", adminDeleteUserProxyCredentialHandler(options.DB))
		r.Get("/users/{user}/paths", adminUserPathsHandler(options.DB))
		r.Get("/users/{user}/path-sources", adminUserPathSourcesHandler(options.DB))
		r.Post("/users/{user}/paths", adminGrantUserPathHandler(options.DB))
		r.Patch("/users/{user}/paths", adminChangeUserPathSelectionHandler(options.DB))
		r.Delete("/users/{user}/paths/{path}", adminRevokeUserPathHandler(options.DB))
		r.Get("/users/{user}/connection-info", adminUserConnectionInfoHandler(options.DB))
		r.Get("/users/{user}/node-info", adminUserNodeInfoHandler(options.DB))
		r.Put("/users/{user}/mihomo-profile", adminAssignUserMihomoProfileHandler(options.DB))
		r.Get("/mihomo/profiles", adminListMihomoProfilesHandler(options.DB))
		r.Post("/mihomo/profiles", adminCreateMihomoProfileHandler(options.DB))
		r.Get("/mihomo/profiles/{profile}", adminMihomoProfileHandler(options.DB))
		r.Patch("/mihomo/profiles/{profile}", adminUpdateMihomoProfileHandler(options.DB))
		r.Post("/mihomo/profiles/{profile}/preview", adminPreviewMihomoProfileHandler(options.DB))
		r.Get("/mihomo/profiles/{profile}/subscription", adminMihomoProfileSubscriptionHandler(options.DB))
		r.Post("/mihomo/profiles/{profile}/subscription", adminIssueMihomoProfileSubscriptionHandler(options.DB))
		r.Post("/mihomo/profiles/{profile}/subscription/rotate", adminRotateMihomoProfileSubscriptionHandler(options.DB))
		r.Delete("/mihomo/profiles/{profile}/subscription", adminRevokeMihomoProfileSubscriptionHandler(options.DB))
		r.Get("/mihomo/rewrite-templates", adminListMihomoRewriteTemplatesHandler(options.DB))
		r.Post("/mihomo/rewrite-templates", adminCreateMihomoRewriteTemplateHandler(options.DB))
		r.Patch("/mihomo/rewrite-templates/{template}", adminUpdateMihomoRewriteTemplateHandler(options.DB))
		r.Get("/users/{user}/traffic", adminUserTrafficHandler(options.DB))
		r.Get("/traffic/users", adminTrafficUsersHandler(options.DB))
		r.Get("/network-events", adminNetworkEventsHandler(options.DB))
		r.Post("/nodes/{node}/config/publish", adminPublishConfigHandler(options.DB))
		registerTelemetryRoutes(r, options.DB, favicons)
	})
	if options.ArtifactDir != "" {
		router.Handle("/artifacts/*", http.StripPrefix("/artifacts/", http.FileServer(http.Dir(options.ArtifactDir))))
	}
	adminMount := adminPrefix + "/admin"
	if adminPrefix == "" {
		router.Get("/", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, adminMount+"/", http.StatusFound)
		})
	}
	router.Handle(adminMount, webui.Handler(adminMount))
	router.Handle(adminMount+"/*", webui.Handler(adminMount))
	return router
}

const slowRequestThreshold = 500 * time.Millisecond

func requestLogMiddleware(logger *zerolog.Logger, adminPrefix string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}
			duration := time.Since(start)
			route := ""
			if rctx := chi.RouteContext(r.Context()); rctx != nil {
				route = rctx.RoutePattern()
			}
			if adminPrefix != "" {
				route = strings.TrimPrefix(route, adminPrefix)
			}
			isLongPoll := route == "/api/node/operations/claim"
			if status < 400 && (isLongPoll || duration < slowRequestThreshold) {
				return
			}
			if route == "" {
				route = "(unmatched)"
			}
			event := logger.Warn()
			if status >= 500 {
				event = logger.Error()
			}
			event.
				Str("method", r.Method).
				Str("route", route).
				Int("status", status).
				Int("bytes", ww.BytesWritten()).
				Int64("duration_ms", duration.Milliseconds()).
				Msg("http request")
		})
	}
}

func adminRoutePrefix(pathToken string) string {
	pathToken = strings.Trim(strings.TrimSpace(pathToken), "/")
	if pathToken == "" {
		return ""
	}
	return "/" + pathToken
}

func installScriptHandler(options Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		script, err := install.Script(install.ScriptData{
			Repo:            options.Repo,
			BoxFleetVersion: nodeReleaseVersion(options),
			AgentVersion:    options.AgentVersion,
			SingBoxVersion:  options.SingBoxVersion,
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(script)
	}
}

func nodeConfigHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeName, ok := authenticateNode(w, r, store)
		if !ok {
			return
		}
		// An administratively disabled node keeps a valid token (status set via
		// PATCH, not the token-revoking decommission path), so its agent daemon
		// still polls here. Signal it to stop serving (systemctl stop sing-box)
		// instead of handing back config; re-enabling resumes normal config.
		node, err := store.GetNode(r.Context(), nodeName)
		if err != nil {
			// Fail closed: serving the enabled path would restart sing-box on a
			// node the operator paused.
			http.Error(w, "node lookup failed", http.StatusInternalServerError)
			return
		}
		if node.Status == "disabled" {
			// Body is a valid no-inbound config so legacy agents that ignore the
			// header still stop serving on apply; new agents act on the header.
			body, err := render.RenderDisabledConfig()
			if err != nil {
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			}
			w.Header().Set("X-BoxFleet-Node-State", "disabled")
			w.Header().Set("X-BoxFleet-Config-Mode", "disabled")
			w.Header().Set("X-BoxFleet-Config-SHA256", db.SHA256Hex(body))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
			_, _ = w.Write([]byte("\n"))
			return
		}
		// Only a node that has never been published falls back to live rendering; a
		// lookup failure must not silently bypass the publish/review workflow.
		status, err := store.GetNodeConfigStatus(r.Context(), nodeName)
		if err != nil {
			http.Error(w, "config status lookup failed", http.StatusInternalServerError)
			return
		}
		var config []byte
		if status.TargetConfigVersionID.Valid {
			version, err := store.GetTargetConfig(r.Context(), nodeName)
			if err != nil {
				http.Error(w, "published config lookup failed", http.StatusInternalServerError)
				return
			}
			config = []byte(version.ConfigJson)
			w.Header().Set("X-BoxFleet-Config-Mode", "published")
			w.Header().Set("X-BoxFleet-Config-Version-ID", version.ID)
			w.Header().Set("X-BoxFleet-Config-Version", fmt.Sprintf("%d", version.Version))
			w.Header().Set("X-BoxFleet-Config-SHA256", version.ConfigHash)
		} else {
			config, err = render.RenderNodeConfig(r.Context(), store, nodeName)
			if err != nil {
				http.Error(w, err.Error(), http.StatusUnprocessableEntity)
				return
			}
			w.Header().Set("X-BoxFleet-Config-Mode", "rendered")
			w.Header().Set("X-BoxFleet-Config-SHA256", db.SHA256Hex(config))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(config)
		_, _ = w.Write([]byte("\n"))
	}
}

func nodeApplyResultHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeName, ok := authenticateNode(w, r, store)
		if !ok {
			return
		}
		var result db.ApplyResult
		if !decodeNodeReport(w, r, maxNodeReportBytes, &result) {
			return
		}
		result.NodeName = nodeName
		if err := store.RecordApplyResult(r.Context(), result); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintln(w, "ok")
	}
}

func nodeHeartbeatHandler(store *db.DB, source string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeName, ok := authenticateNode(w, r, store)
		if !ok {
			return
		}
		var heartbeat db.Heartbeat
		if !decodeNodeReport(w, r, maxNodeReportBytes, &heartbeat) {
			return
		}
		heartbeat.NodeName = nodeName
		if err := store.RecordHeartbeatWithObservedIP(r.Context(), heartbeat, observedRequestIP(r, source)); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintln(w, "ok")
	}
}

func nodeTrafficHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeName, ok := authenticateNode(w, r, store)
		if !ok {
			return
		}
		var report db.TrafficReport
		if !decodeNodeReport(w, r, maxNodeBulkReportBytes, &report) {
			return
		}
		report.NodeName = nodeName
		if err := store.RecordTrafficReport(r.Context(), report); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintln(w, "ok")
	}
}

func nodeMetricsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeName, ok := authenticateNode(w, r, store)
		if !ok {
			return
		}
		var report db.SystemMetricsReport
		if !decodeNodeReport(w, r, maxNodeReportBytes, &report) {
			return
		}
		report.NodeName = nodeName
		if err := store.RecordSystemMetrics(r.Context(), report); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintln(w, "ok")
	}
}

func nodeLegacyLogsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, ok := authenticateNode(w, r, store)
		if !ok {
			return
		}
		var payload json.RawMessage
		if !decodeNodeReport(w, r, maxNodeBulkReportBytes, &payload) {
			return
		}
		// Keep accepting authenticated legacy journal/system log reports as a no-op
		// so un-upgraded v0.9.0 agents advance their cursors instead of retrying.
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintln(w, "ok")
	}
}

func decodeNodeReport(w http.ResponseWriter, r *http.Request, limit int64, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := json.NewDecoder(r.Body).Decode(target); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return false
		}
		http.Error(w, "invalid json", http.StatusBadRequest)
		return false
	}
	return true
}

func authenticateNode(w http.ResponseWriter, r *http.Request, store *db.DB) (string, bool) {
	nodeName := strings.TrimSpace(r.Header.Get("X-BoxFleet-Node"))
	if nodeName == "" {
		nodeName = strings.TrimSpace(r.URL.Query().Get("node"))
	}
	if nodeName == "" {
		http.Error(w, "missing node name", http.StatusBadRequest)
		return "", false
	}
	rawToken := bearerToken(r.Header.Get("Authorization"))
	if rawToken == "" {
		http.Error(w, "missing bearer token", http.StatusUnauthorized)
		return "", false
	}
	canonicalName, ok, err := store.AuthenticateNodeToken(r.Context(), nodeName, rawToken)
	if err != nil {
		http.Error(w, "token verification failed", http.StatusInternalServerError)
		return "", false
	}
	if !ok {
		http.Error(w, "invalid bearer token", http.StatusUnauthorized)
		return "", false
	}
	w.Header().Set(model.CanonicalNodeNameHeader, canonicalName)
	return canonicalName, true
}

func adminSecurityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}
