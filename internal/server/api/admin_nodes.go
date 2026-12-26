package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/haoxin/boxfleet/internal/agent"
	"github.com/haoxin/boxfleet/internal/model"
	"github.com/haoxin/boxfleet/internal/server/db"
)

type adminNodesPage struct {
	Nodes  []adminNode `json:"nodes"`
	Total  int64       `json:"total"`
	Limit  int64       `json:"limit"`
	Offset int64       `json:"offset"`
}

type adminNode struct {
	Network         *db.NodeNetworkSummary `json:"network,omitempty"`
	ID              string                 `json:"id"`
	Name            string                 `json:"name"`
	PublicHost      string                 `json:"public_host"`
	CountryCode     string                 `json:"country_code,omitempty"`
	Status          string                 `json:"status"`
	SingBoxVersion  string                 `json:"sing_box_version"`
	LastSeenAt      string                 `json:"last_seen_at"`
	DeletedAt       string                 `json:"deleted_at"`
	TargetVersion   string                 `json:"target_version,omitempty"`
	CurrentVersion  string                 `json:"current_version,omitempty"`
	ApplyStatus     string                 `json:"apply_status,omitempty"`
	ApplyError      string                 `json:"apply_error,omitempty"`
	LatestHeartbeat string                 `json:"latest_heartbeat,omitempty"`
	AgentVersion    string                 `json:"agent_version,omitempty"`
	AgentGOOS       string                 `json:"agent_goos,omitempty"`
	AgentGOARCH     string                 `json:"agent_goarch,omitempty"`
	Capabilities    []string               `json:"capabilities,omitempty"`
	ActiveOperation *db.NodeOperation      `json:"active_operation,omitempty"`
	// HasActiveToken distinguishes a reversible pause (disabled, token intact)
	// from a decommission (disabled, tokens revoked) so the UI does not offer to
	// re-enable a node whose agent could never authenticate.
	HasActiveToken bool                 `json:"has_active_token"`
	// Hosts is the full ordered host list; public_host mirrors Hosts[0]. Each
	// selected host produces a client connection profile.
	Hosts           []db.NodeHost                 `json:"hosts,omitempty"`
	TrafficCycle    *db.NodeTrafficCycle          `json:"traffic_cycle,omitempty"`
	TrafficProvider *db.NodeTrafficProviderStatus `json:"traffic_provider,omitempty"`
	HostSpecs       *db.HostSpecs                 `json:"host_specs,omitempty"`
	LiveMetrics     *db.SystemMetricsReport       `json:"live_metrics,omitempty"`
	NATProfile      *db.NodeNATProfile            `json:"nat_profile,omitempty"`
}

type adminNodePayload struct {
	Name        string `json:"name"`
	PublicHost  string `json:"public_host"`
	CountryCode string `json:"country_code"`
	Status      string `json:"status"`
}

type adminNodePatchPayload struct {
	// Omitted (null) fields are preserved; an explicit value is written.
	// Status-only updates preserve the node name and hosts.
	Name       *string `json:"name"`
	PublicHost *string `json:"public_host"`
	// Hosts, when present, replaces the full host list (the edit dialog sends it
	// and public_host is then derived from the first entry). Single-host clients
	// may still send public_host instead.
	Hosts        *[]db.NodeHost       `json:"hosts"`
	CountryCode     *string                      `json:"country_code"`
	TrafficQuota    *db.NodeTrafficQuota         `json:"traffic_quota"`
	TrafficProvider *db.NodeTrafficProviderInput `json:"traffic_provider"`
	Status          *string                      `json:"status"`
}

type adminNodeBootstrapPayload struct {
	Name        string `json:"name"`
	PublicHost  string `json:"public_host"`
	CountryCode string `json:"country_code"`
	ServerURL   string `json:"server_url"`
	SingBoxURL  string `json:"sing_box_url"`
}

type adminNodeBootstrapResponse struct {
	Node             adminNode `json:"node"`
	BootstrapString  string    `json:"bootstrap_string"`
	InstallScriptURL string    `json:"install_script_url"`
}

func adminNodesHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if adminPageRequested(r) {
			sortCol := strings.TrimSpace(r.URL.Query().Get("sort"))
			direction := strings.TrimSpace(r.URL.Query().Get("direction"))
			limit := queryLimit(r, 50)
			offset := queryOffset(r)
			if sortCol == "traffic" {
				allPage, err := store.ListNodesPage(r.Context(), db.NodeFilter{
					Search:  strings.TrimSpace(r.URL.Query().Get("search")),
					Status:  strings.TrimSpace(r.URL.Query().Get("status")),
					Deleted: deletedFilter(r),
					Sort:    "name",
					Limit:   10000,
					Offset:  0,
				})
				if err != nil {
					writeAdminError(w, err)
					return
				}
				nodes, err := adminNodesFromDB(r.Context(), store, allPage.Nodes)
				if err != nil {
					writeAdminError(w, err)
					return
				}
				sortAdminNodesByTraffic(nodes, strings.EqualFold(direction, "desc"))
				start := int(offset)
				if start > len(nodes) {
					start = len(nodes)
				}
				end := start + int(limit)
				if end > len(nodes) {
					end = len(nodes)
				}
				writeJSON(w, adminNodesPage{
					Nodes:  nodes[start:end],
					Total:  allPage.Total,
					Limit:  limit,
					Offset: offset,
				})
				return
			}
			page, err := store.ListNodesPage(r.Context(), db.NodeFilter{
				Search:    strings.TrimSpace(r.URL.Query().Get("search")),
				Status:    strings.TrimSpace(r.URL.Query().Get("status")),
				Deleted:   deletedFilter(r),
				Sort:      sortCol,
				Direction: direction,
				Limit:     limit,
				Offset:    offset,
			})
			if err != nil {
				writeAdminError(w, err)
				return
			}
			nodes, err := adminNodesFromDB(r.Context(), store, page.Nodes)
			if err != nil {
				writeAdminError(w, err)
				return
			}
			writeJSON(w, adminNodesPage{
				Nodes:  nodes,
				Total:  page.Total,
				Limit:  page.Limit,
				Offset: page.Offset,
			})
			return
		}
		nodes, err := listAdminNodes(r, store)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, nodes)
	}
}

func sortAdminNodesByTraffic(nodes []adminNode, desc bool) {
	sort.SliceStable(nodes, func(i, j int) bool {
		ci, cj := nodes[i].TrafficCycle, nodes[j].TrafficCycle
		var pi, pj float64
		var ui, uj int64
		if ci != nil {
			pi = ci.Percent
			ui = ci.UsedBytes
		}
		if cj != nil {
			pj = cj.Percent
			uj = cj.UsedBytes
		}
		if pi != pj {
			if desc {
				return pi > pj
			}
			return pi < pj
		}
		if ui != uj {
			if desc {
				return ui > uj
			}
			return ui < uj
		}
		return nodes[i].Name < nodes[j].Name
	})
}

func adminCreateNodeHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		payload, ok := decodeJSON[adminNodePayload](w, r)
		if !ok {
			return
		}
		node, err := store.CreateNode(r.Context(), payload.Name, payload.PublicHost)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		if strings.TrimSpace(payload.CountryCode) != "" {
			code := payload.CountryCode
			node, err = store.UpdateNodeByName(r.Context(), node.ID, db.UpdateNodeParams{
				Name:        node.Name,
				PublicHost:  node.PublicHost,
				Hosts:       node.Hosts,
				CountryCode: &code,
				Status:      node.Status,
			})
			if err != nil {
				writeAdminError(w, err)
				return
			}
		}
		resp, err := adminNodeResponse(r.Context(), store, node)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, resp)
	}
}

func adminCreateNodeBootstrapHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		payload, ok := decodeJSON[adminNodeBootstrapPayload](w, r)
		if !ok {
			return
		}
		publicHost := strings.TrimSpace(payload.PublicHost)
		if publicHost == "" {
			publicHost = strings.TrimSpace(payload.Name)
		}
		node, err := store.CreateNode(r.Context(), payload.Name, publicHost)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		if strings.TrimSpace(payload.CountryCode) != "" {
			code := payload.CountryCode
			node, err = store.UpdateNodeByName(r.Context(), node.ID, db.UpdateNodeParams{
				Name:        node.Name,
				PublicHost:  node.PublicHost,
				Hosts:       node.Hosts,
				CountryCode: &code,
				Status:      node.Status,
			})
			if err != nil {
				writeAdminError(w, err)
				return
			}
		}
		// Enrolled nodes start pending until their agent's first authenticated
		// heartbeat activates them (RecordHeartbeat), so an un-checked-in node
		// stays out of rendering/publishing and the enroll dialog's promise holds.
		if err := store.SetNodeStatus(r.Context(), node.Name, "pending"); err != nil {
			writeAdminError(w, err)
			return
		}
		node.Status = "pending"
		serverURL := strings.TrimRight(strings.TrimSpace(payload.ServerURL), "/")
		if serverURL == "" {
			serverURL = requestBaseURL(r)
		}
		resp, err := bootstrapResponseForNode(r.Context(), store, node, serverURL, strings.TrimSpace(payload.SingBoxURL))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, resp)
	}
}

// adminReenrollNodeHandler re-issues a bootstrap string for an existing node so
// its install command can be shown again after the one-time enroll dialog was
// closed, or so a rebuilt/decommissioned node can be brought back online. It is
// deliberately restricted: an active node keeps its working token (no need, and
// minting extra tokens for a live agent is undesirable), and a paused node
// (disabled but token intact) should be re-enabled, not re-enrolled. Only a
// pending node (bootstrap lost before first check-in) or a decommissioned node
// (disabled with no valid token) qualifies.
func adminReenrollNodeHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := chi.URLParam(r, "node")
		// Body is optional; honor server_url / sing_box_url overrides when present,
		// but reject malformed JSON rather than revoking tokens on a bad request.
		var payload adminNodeBootstrapPayload
		if r.Body != nil {
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
				writeAdminError(w, fmt.Errorf("invalid request body: %w", err))
				return
			}
		}
		node, issued, err := store.ReenrollNode(r.Context(), name)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		serverURL := strings.TrimRight(strings.TrimSpace(payload.ServerURL), "/")
		if serverURL == "" {
			serverURL = requestBaseURL(r)
		}
		resp, err := buildBootstrapResponse(r.Context(), store, node, issued, serverURL, strings.TrimSpace(payload.SingBoxURL))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, resp)
	}
}

// bootstrapResponseForNode issues a fresh node token and builds the bootstrap
// string + install command response for initial enrollment.
func bootstrapResponseForNode(ctx context.Context, store *db.DB, node db.Node, serverURL, singBoxURL string) (adminNodeBootstrapResponse, error) {
	issued, err := store.IssueNodeToken(ctx, node.Name)
	if err != nil {
		return adminNodeBootstrapResponse{}, err
	}
	return buildBootstrapResponse(ctx, store, node, issued, serverURL, singBoxURL)
}

func buildBootstrapResponse(ctx context.Context, store *db.DB, node db.Node, issued db.IssuedNodeToken, serverURL, singBoxURL string) (adminNodeBootstrapResponse, error) {
	bootstrapString, err := model.EncodeBootstrap(model.BootstrapConfig{
		NodeName:        issued.NodeName,
		Token:           issued.Token,
		ServerURL:       serverURL,
		SingBoxURL:      singBoxURL,
		InstallDir:      agent.DefaultInstallDir,
		AgentConfigPath: agent.DefaultConfigPath,
		V2RayAPIAddress: agent.DefaultV2RayAPIAddress,
	})
	if err != nil {
		return adminNodeBootstrapResponse{}, err
	}
	nodeResp, err := adminNodeResponse(ctx, store, node)
	if err != nil {
		return adminNodeBootstrapResponse{}, err
	}
	return adminNodeBootstrapResponse{
		Node:             nodeResp,
		BootstrapString:  bootstrapString,
		InstallScriptURL: serverURL + "/install.sh",
	}, nil
}

func adminNodeHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, err := store.GetNode(r.Context(), chi.URLParam(r, "node"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		nodes, err := adminNodesFromDB(r.Context(), store, []db.Node{node})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, nodes[0])
	}
}

func adminNodeMetricsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result, err := store.NodeMetricsSeries(
			r.Context(),
			chi.URLParam(r, "node"),
			strings.TrimSpace(r.URL.Query().Get("range")),
		)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, result)
	}
}

func adminUpdateNodeHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		existing, err := store.GetNode(r.Context(), chi.URLParam(r, "node"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		payload, ok := decodeJSON[adminNodePatchPayload](w, r)
		if !ok {
			return
		}
		params := db.UpdateNodeParams{
			Name:       existing.Name,
			PublicHost: existing.PublicHost,
			Hosts:      existing.Hosts,
			Status:     existing.Status,
		}
		if payload.Name != nil {
			params.Name = *payload.Name
		}
		if payload.Hosts != nil {
			params.Hosts = *payload.Hosts
		} else if payload.PublicHost != nil {
			// Single-host edit: replace the whole list with just this address.
			params.Hosts = nil
			params.PublicHost = *payload.PublicHost
		}
		if payload.Status != nil {
			params.Status = *payload.Status
		}
		if payload.CountryCode != nil {
			params.CountryCode = payload.CountryCode
		}
		if payload.TrafficQuota != nil {
			params.TrafficQuota = payload.TrafficQuota
		}
		if payload.TrafficProvider != nil {
			if _, err := store.ConfigureNodeTrafficProvider(r.Context(), existing.ID, *payload.TrafficProvider); err != nil {
				writeAdminError(w, err)
				return
			}
		}
		node, err := store.UpdateNodeByName(r.Context(), chi.URLParam(r, "node"), params)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		resp, err := adminNodeResponse(r.Context(), store, node)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, resp)
	}
}

func adminSyncNodeTrafficProviderHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeRef := chi.URLParam(r, "node")
		if _, err := store.SyncNodeTrafficProvider(r.Context(), nodeRef); err != nil {
			writeAdminError(w, err)
			return
		}
		node, err := store.GetNode(r.Context(), nodeRef)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		resp, err := adminNodeResponse(r.Context(), store, node)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, resp)
	}
}

func adminDeleteNodeHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, err := store.SoftDeleteNode(r.Context(), chi.URLParam(r, "node"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		resp, err := adminNodeResponse(r.Context(), store, node)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, resp)
	}
}

func adminRestoreNodeHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, err := store.RestoreNode(r.Context(), chi.URLParam(r, "node"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		resp, err := adminNodeResponse(r.Context(), store, node)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, resp)
	}
}

func adminNodeStatusHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		node, err := store.GetNode(r.Context(), chi.URLParam(r, "node"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		status, err := store.GetNodeConfigStatus(r.Context(), node.Name)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		resp, err := adminNodeResponse(r.Context(), store, node)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		applyAdminNodeStatus(&resp, status)
		writeJSON(w, resp)
	}
}

func listAdminNodes(r *http.Request, store *db.DB) ([]adminNode, error) {
	nodes, err := store.ListNodes(r.Context())
	if err != nil {
		return nil, err
	}
	return adminNodesFromDB(r.Context(), store, nodes)
}

func adminNodesFromDB(ctx context.Context, store *db.DB, nodes []db.Node) ([]adminNode, error) {
	statuses, err := store.ListNodeConfigStatuses(ctx)
	if err != nil {
		return nil, err
	}
	statusByNode := make(map[string]db.NodeConfigStatus, len(statuses))
	for _, status := range statuses {
		statusByNode[status.NodeID] = status
	}
	tokenNames, err := store.ListNodeNamesWithActiveTokens(ctx)
	if err != nil {
		return nil, err
	}
	hasToken := make(map[string]bool, len(tokenNames))
	for _, name := range tokenNames {
		hasToken[name] = true
	}
	activeOperations, err := store.ListActiveNodeOperations(ctx)
	if err != nil {
		return nil, err
	}
	operationByNodeID := make(map[string]db.NodeOperation, len(activeOperations))
	for _, operation := range activeOperations {
		operationByNodeID[operation.NodeID] = operation
	}
	ids := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if !node.DeletedAt.Valid {
			ids = append(ids, node.ID)
		}
	}
	networks, err := store.NodeNetworkSummaries(ctx, ids)
	if err != nil {
		return nil, err
	}
	countryCodes, err := store.ListNodeCountryCodes(ctx)
	if err != nil {
		return nil, err
	}
	trafficCycles, err := store.NodeTrafficCycles(ctx, ids, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	trafficProviders, err := store.ListNodeTrafficProviders(ctx)
	if err != nil {
		return nil, err
	}
	hostSpecs, err := store.ListNodeHostSpecs(ctx)
	if err != nil {
		return nil, err
	}
	natProfiles, err := store.ListNodeNATProfiles(ctx)
	if err != nil {
		return nil, err
	}
	liveMetrics := store.LiveNodeMetrics(ids)
	out := make([]adminNode, 0, len(nodes))
	for _, node := range nodes {
		// Base off adminNodeFromNode so list responses carry the same fields as
		// single-node responses (notably Hosts) instead of a divergent literal.
		item := adminNodeFromNode(node)
		if code := countryCodes[node.ID]; code != "" {
			item.CountryCode = code
		}
		if network, ok := networks[node.ID]; ok {
			item.Network = &network
		}
		if cycle, ok := trafficCycles[node.ID]; ok {
			cycleCopy := cycle
			item.TrafficCycle = &cycleCopy
		}
		if prov, ok := trafficProviders[node.ID]; ok {
			provCopy := prov
			item.TrafficProvider = &provCopy
		}
		if specs, ok := hostSpecs[node.ID]; ok {
			specsCopy := specs
			item.HostSpecs = &specsCopy
		}
		if metrics, ok := liveMetrics[node.ID]; ok {
			metricsCopy := metrics
			item.LiveMetrics = &metricsCopy
		}
		if nat, ok := natProfiles[node.ID]; ok {
			natCopy := nat
			item.NATProfile = &natCopy
		}
		item.HasActiveToken = !node.DeletedAt.Valid && hasToken[node.Name]
		if operation, ok := operationByNodeID[node.ID]; ok {
			operationCopy := operation
			item.ActiveOperation = &operationCopy
		}
		if status, ok := statusByNode[node.ID]; ok {
			applyAdminNodeStatus(&item, status)
		}
		out = append(out, item)
	}
	return out, nil
}

func adminNodeFromNode(node db.Node) adminNode {
	return adminNode{
		ID:             node.ID,
		Name:           node.Name,
		PublicHost:     node.PublicHost,
		CountryCode:    node.CountryCode,
		Status:         node.Status,
		SingBoxVersion: node.SingBoxVersion,
		LastSeenAt:     nullString(node.LastSeenAt),
		DeletedAt:      nullString(node.DeletedAt),
		Hosts:          node.Hosts,
	}
}

// adminNodeResponse builds a single-node response with has_active_token filled
// in, so single-node endpoints carry the same paused-vs-decommissioned signal
// the list endpoint does.
func adminNodeResponse(ctx context.Context, store *db.DB, node db.Node) (adminNode, error) {
	item := adminNodeFromNode(node)
	if node.DeletedAt.Valid {
		return item, nil
	}
	has, err := store.NodeHasActiveToken(ctx, node.Name)
	if err != nil {
		return adminNode{}, err
	}
	item.HasActiveToken = has
	networks, err := store.NodeNetworkSummaries(ctx, []string{node.ID})
	if err != nil {
		return adminNode{}, err
	}
	network := networks[node.ID]
	item.Network = &network
	countryCodes, err := store.ListNodeCountryCodes(ctx)
	if err != nil {
		return adminNode{}, err
	}
	if code := countryCodes[node.ID]; code != "" {
		item.CountryCode = code
	}
	trafficCycles, err := store.NodeTrafficCycles(ctx, []string{node.ID}, time.Now().UTC())
	if err != nil {
		return adminNode{}, err
	}
	if cycle, ok := trafficCycles[node.ID]; ok {
		cycleCopy := cycle
		item.TrafficCycle = &cycleCopy
	}
	trafficProviders, err := store.ListNodeTrafficProviders(ctx)
	if err != nil {
		return adminNode{}, err
	}
	if prov, ok := trafficProviders[node.ID]; ok {
		provCopy := prov
		item.TrafficProvider = &provCopy
	}
	hostSpecs, err := store.ListNodeHostSpecs(ctx)
	if err != nil {
		return adminNode{}, err
	}
	if specs, ok := hostSpecs[node.ID]; ok {
		specsCopy := specs
		item.HostSpecs = &specsCopy
	}
	natProfiles, err := store.ListNodeNATProfiles(ctx)
	if err != nil {
		return adminNode{}, err
	}
	if nat, ok := natProfiles[node.ID]; ok {
		natCopy := nat
		item.NATProfile = &natCopy
	}
	if metrics, ok := store.LiveNodeMetrics([]string{node.ID})[node.ID]; ok {
		metricsCopy := metrics
		item.LiveMetrics = &metricsCopy
	}
	return item, nil
}

// applyAdminNodeStatus overlays the config/apply projection onto a node
// response. A status row alone can never produce an adminNode: has_active_token
// is not derivable from it, and a response that silently reported false would
// read as decommissioned.
func applyAdminNodeStatus(item *adminNode, status db.NodeConfigStatus) {
	item.TargetVersion = nullInt(status.TargetVersion)
	item.CurrentVersion = nullInt(status.CurrentVersion)
	item.ApplyStatus = status.LastApplyStatus
	item.ApplyError = status.LastApplyError
	item.LatestHeartbeat = nullString(status.LatestHeartbeat)
	item.AgentVersion = status.AgentVersion
	item.AgentGOOS = status.AgentGOOS
	item.AgentGOARCH = status.AgentGOARCH
	item.Capabilities = status.Capabilities
	item.SingBoxVersion = status.SingBoxVersion
}
