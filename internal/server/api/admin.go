package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/haoxin/boxfleet/internal/server/db"
	"github.com/haoxin/boxfleet/internal/server/install"
)

type adminOverview struct {
	Nodes         []adminNode        `json:"nodes"`
	Users         []adminUser        `json:"users"`
	Traffic       []adminUserTraffic `json:"traffic"`
	SystemLogs    []adminSystemLog   `json:"system_logs"`
	SystemLogNote string             `json:"system_log_note"`
	Release       adminRelease       `json:"release"`
}

type adminRelease struct {
	NodeRelease     string `json:"node_release"`
	Repo            string `json:"repo"`
	BoxFleetVersion string `json:"boxfleet_version"`
	AgentVersion    string `json:"agent_version"`
	SingBoxVersion  string `json:"sing_box_version"`
	UpdatesEnabled  bool   `json:"updates_enabled"`
	UpdateError     string `json:"update_error,omitempty"`
}

type adminSettings struct {
	NetworkEventRetentionDays int64 `json:"network_event_retention_days"`
}

type adminSettingsPayload struct {
	NetworkEventRetentionDays *int64 `json:"network_event_retention_days"`
}

func adminAuthMiddleware(token string, allowInsecure bool) func(http.Handler) http.Handler {
	token = strings.TrimSpace(token)
	tokenDigest := sha256.Sum256([]byte(token))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if token == "" {
				if !allowInsecure {
					http.Error(w, "admin token is not configured", http.StatusServiceUnavailable)
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			presentedDigest := sha256.Sum256([]byte(bearerToken(r.Header.Get("Authorization"))))
			if subtle.ConstantTimeCompare(presentedDigest[:], tokenDigest[:]) != 1 {
				http.Error(w, "invalid admin token", http.StatusUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func adminOverviewHandler(store *db.DB, options Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodes, err := listAdminNodes(r, store)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		users, err := listAdminUsers(r, store)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		traffic, err := listAdminTraffic(r, store)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		systemLogs, err := store.ListRecentSystemLogs(r.Context(), "", 10)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminOverview{
			Nodes:         nodes,
			Users:         users,
			Traffic:       traffic,
			SystemLogs:    adminSystemLogs(systemLogs),
			SystemLogNote: "",
			Release: adminRelease{
				Repo:            releaseRepo(options),
				BoxFleetVersion: releaseVersion(options),
				AgentVersion:    releaseAgentVersion(options),
				SingBoxVersion:  releaseSingBoxVersion(options),
			},
		})
	}
}

func releaseRepo(options Options) string {
	repo := strings.TrimSpace(options.Repo)
	if repo == "" {
		return install.DefaultRepo
	}
	return repo
}

func releaseVersion(options Options) string {
	version := strings.TrimSpace(options.Version)
	if version == "" {
		return "dev"
	}
	return version
}

func releaseAgentVersion(options Options) string {
	version := strings.TrimSpace(options.AgentVersion)
	if version == "" {
		return nodeReleaseVersion(options)
	}
	return version
}

// A server-only deployment can retain the published node artifact contract.
// The server keeps its own truthful build identity in releaseVersion.
func nodeReleaseVersion(options Options) string {
	if release := strings.TrimSpace(options.NodeRelease); release != "" {
		return release
	}
	return releaseVersion(options)
}

func releaseSingBoxVersion(options Options) string {
	version := strings.TrimSpace(options.SingBoxVersion)
	if version == "" {
		return install.DefaultSingBoxVersion
	}
	return version
}

func requestBaseURL(r *http.Request) string {
	proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if proto == "" {
		if r.TLS != nil {
			proto = "https"
		} else {
			proto = "http"
		}
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	return proto + "://" + host
}

func adminSettingsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		settings, err := store.AdminSettings(r.Context())
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminSettingsFromDB(settings))
	}
}

func adminUpdateSettingsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var payload adminSettingsPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if payload.NetworkEventRetentionDays != nil {
			if err := store.SetNetworkEventRetentionDays(r.Context(), *payload.NetworkEventRetentionDays); err != nil {
				writeAdminError(w, err)
				return
			}
		}
		settings, err := store.AdminSettings(r.Context())
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminSettingsFromDB(settings))
	}
}

func adminSettingsFromDB(settings db.AdminSettings) adminSettings {
	return adminSettings{
		NetworkEventRetentionDays: settings.NetworkEventRetentionDays,
	}
}

func adminDeletionImpactHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := store.ResourceDeletionImpact(r.Context(), r.URL.Query().Get("kind"), r.URL.Query().Get("id"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, result)
	}
}

func stringValue(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

func stringPointerValue(value *string, fallback string) string {
	if value == nil {
		return fallback
	}
	return *value
}

func boolPointerValue(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func intPointerValue(value *int, fallback int) int {
	if value == nil {
		return fallback
	}
	return *value
}

func intValue(value *int, fallback int) int {
	if value == nil {
		return fallback
	}
	return *value
}

type errInvalidJSON string

func (e errInvalidJSON) Error() string {
	return string(e) + " must be valid JSON"
}

func queryLimit(r *http.Request, fallback int64) int64 {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return fallback
	}
	if value > 500 {
		return 500
	}
	return value
}

func adminPageRequested(r *http.Request) bool {
	query := r.URL.Query()
	for _, key := range []string{"limit", "offset", "search", "status", "enabled", "deleted", "node", "sort", "direction"} {
		if strings.TrimSpace(query.Get(key)) != "" {
			return true
		}
	}
	return false
}

func deletedFilter(r *http.Request) string {
	switch strings.ToLower(strings.TrimSpace(r.URL.Query().Get("deleted"))) {
	case "1", "true", "only":
		return "only"
	default:
		return ""
	}
}

func queryOffset(r *http.Request) int64 {
	raw := strings.TrimSpace(r.URL.Query().Get("offset"))
	if raw == "" {
		return 0
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 {
		return 0
	}
	return value
}

func queryOptionalTime(w http.ResponseWriter, r *http.Request, name string) (string, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return "", true
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		writeAdminError(w, fmt.Errorf("%s must be RFC3339 time", name))
		return "", false
	}
	return parsed.UTC().Format(time.RFC3339Nano), true
}

func nullString(value sql.NullString) string {
	if value.Valid {
		return value.String
	}
	return ""
}

func nullInt(value sql.NullInt64) string {
	if value.Valid {
		return strconv.FormatInt(value.Int64, 10)
	}
	return ""
}

func writeAdminError(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnprocessableEntity)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
