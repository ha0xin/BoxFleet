package api

import (
	"context"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/haoxin/boxfleet/internal/server/db"
)

type adminPath struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	DisplayName  string `json:"display_name"`
	EndpointID   string `json:"endpoint_id"`
	ProxyID      string `json:"proxy_id"`
	ProxyName    string `json:"proxy_name"`
	NodeName     string `json:"node_name"`
	HostID       string `json:"host_id"`
	Host         string `json:"host"`
	HostTag      string `json:"host_tag"`
	DialerPathID string `json:"dialer_path_id"`
	Enabled      bool   `json:"enabled"`
	Visibility   string `json:"visibility"`
	Managed      bool   `json:"managed"`
	SortOrder    int    `json:"sort_order"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

type adminPathPayload struct {
	Name         string `json:"name"`
	DisplayName  string `json:"display_name"`
	ProxyID      string `json:"proxy_id"`
	HostID       string `json:"host_id"`
	DialerPathID string `json:"dialer_path_id"`
	Enabled      *bool  `json:"enabled"`
	Visibility   string `json:"visibility"`
	SortOrder    int    `json:"sort_order"`
}

type adminPathPatchPayload struct {
	Name         *string `json:"name"`
	DisplayName  *string `json:"display_name"`
	ProxyID      *string `json:"proxy_id"`
	HostID       *string `json:"host_id"`
	DialerPathID *string `json:"dialer_path_id"`
	Enabled      *bool   `json:"enabled"`
	Visibility   *string `json:"visibility"`
	SortOrder    *int    `json:"sort_order"`
}

type adminPathAccess struct {
	ID          string            `json:"id"`
	PathID      string            `json:"path_id"`
	ProxyUserID string            `json:"proxy_user_id"`
	Enabled     bool              `json:"enabled"`
	DeletedAt   string            `json:"deleted_at"`
	CreatedAt   string            `json:"created_at"`
	UpdatedAt   string            `json:"updated_at"`
	DirectGrant *bool             `json:"direct_grant,omitempty"`
	Groups      []db.PathGroupRef `json:"groups,omitempty"`
}

func adminPathsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		paths, err := store.ListPathsForAdmin(ctx)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		if len(paths) == 0 {
			writeJSON(w, []adminPath{})
			return
		}
		endpoints, err := store.ListEndpoints(ctx)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		proxies, err := store.ListProxies(ctx, "")
		if err != nil {
			writeAdminError(w, err)
			return
		}
		nodes, err := store.ListNodes(ctx)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		endpointByID := make(map[string]db.Endpoint, len(endpoints))
		for _, ep := range endpoints {
			endpointByID[ep.ID] = ep
		}
		proxyByID := make(map[string]db.Proxy, len(proxies))
		for _, proxy := range proxies {
			proxyByID[proxy.ID] = proxy
		}
		nodeByID := make(map[string]db.Node, len(nodes))
		for _, node := range nodes {
			nodeByID[node.ID] = node
		}
		out := make([]adminPath, 0, len(paths))
		for _, path := range paths {
			endpoint, ok := endpointByID[path.EndpointID]
			if !ok {
				writeAdminError(w, fmt.Errorf("endpoint %q not found", path.EndpointID))
				return
			}
			proxy, ok := proxyByID[endpoint.ProxyID]
			if !ok {
				writeAdminError(w, fmt.Errorf("proxy %q not found", endpoint.ProxyID))
				return
			}
			node, ok := nodeByID[proxy.NodeID]
			if !ok {
				writeAdminError(w, fmt.Errorf("node %q not found", proxy.NodeName))
				return
			}
			host, err := resolveSelectedHost(node, endpoint.HostID, proxy.Name)
			if err != nil {
				writeAdminError(w, err)
				return
			}
			out = append(out, buildAdminPath(path, endpoint, proxy, host))
		}
		writeJSON(w, out)
	}
}

func adminCreatePathHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		payload, ok := decodeJSON[adminPathPayload](w, r)
		if !ok {
			return
		}
		endpoint, err := store.EnsureEndpoint(r.Context(), payload.ProxyID, payload.HostID)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		path, err := store.CreatePath(r.Context(), db.CreatePathParams{
			Name: payload.Name, DisplayName: payload.DisplayName, EndpointID: endpoint.ID,
			DialerPathID: payload.DialerPathID, Enabled: ptrOr(payload.Enabled, true),
			Visibility: payload.Visibility, SortOrder: payload.SortOrder,
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		item, err := adminPathFromDB(r.Context(), store, path)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, item)
	}
}

func adminUpdatePathHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pathID := chi.URLParam(r, "path")
		existing, err := store.GetPath(r.Context(), pathID)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		payload, ok := decodeJSON[adminPathPatchPayload](w, r)
		if !ok {
			return
		}
		endpointID := existing.EndpointID
		if (payload.ProxyID == nil) != (payload.HostID == nil) {
			writeAdminError(w, fmt.Errorf("proxy_id and host_id must be updated together"))
			return
		}
		if payload.ProxyID != nil {
			endpoint, err := store.EnsureEndpoint(r.Context(), *payload.ProxyID, *payload.HostID)
			if err != nil {
				writeAdminError(w, err)
				return
			}
			endpointID = endpoint.ID
		}
		path, err := store.UpdatePath(r.Context(), db.UpdatePathParams{
			ID:           pathID,
			Name:         ptrOr(payload.Name, existing.Name),
			DisplayName:  ptrOr(payload.DisplayName, existing.DisplayName),
			EndpointID:   endpointID,
			DialerPathID: ptrOr(payload.DialerPathID, existing.DialerPathID.String),
			Enabled:      ptrOr(payload.Enabled, existing.Enabled),
			Visibility:   ptrOr(payload.Visibility, existing.Visibility),
			Managed:      existing.Managed,
			SortOrder:    ptrOr(payload.SortOrder, existing.SortOrder),
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		item, err := adminPathFromDB(r.Context(), store, path)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, item)
	}
}

func adminDeletePathHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := store.DeletePath(r.Context(), chi.URLParam(r, "path")); err != nil {
			writeAdminError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func adminUserPathsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accesses, err := store.ListActivePathAccessesByUser(r.Context(), chi.URLParam(r, "user"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		out := make([]adminPathAccess, 0, len(accesses))
		sources, err := store.UserPathSources(r.Context(), chi.URLParam(r, "user"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		for _, access := range accesses {
			row := adminPathAccessFromDB(access)
			source := sources[access.PathID]
			row.DirectGrant = &source.Direct
			row.Groups = source.Groups
			out = append(out, row)
		}
		writeJSON(w, out)
	}
}

func adminGrantUserPathHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		payload, ok := decodeJSON[struct {
			PathID string `json:"path_id"`
		}](w, r)
		if !ok {
			return
		}
		access, err := store.GrantPathToUser(r.Context(), chi.URLParam(r, "user"), payload.PathID)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminPathAccessFromDB(access))
	}
}

func adminRevokeUserPathHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		access, err := store.RevokePathAccess(r.Context(), chi.URLParam(r, "user"), chi.URLParam(r, "path"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminPathAccessFromDB(access))
	}
}

func adminPathFromDB(ctx context.Context, store *db.DB, path db.Path) (adminPath, error) {
	endpoint, err := store.GetEndpoint(ctx, path.EndpointID)
	if err != nil {
		return adminPath{}, err
	}
	proxy, host, err := store.ResolveEndpoint(ctx, endpoint)
	if err != nil {
		return adminPath{}, err
	}
	return buildAdminPath(path, endpoint, proxy, host), nil
}

func buildAdminPath(path db.Path, endpoint db.Endpoint, proxy db.Proxy, host db.NodeHost) adminPath {
	return adminPath{
		ID: path.ID, Name: path.Name, DisplayName: path.DisplayName,
		EndpointID: endpoint.ID, ProxyID: proxy.ID, ProxyName: proxy.Name,
		NodeName: proxy.NodeName, HostID: host.ID, Host: host.Host, HostTag: host.Tag,
		DialerPathID: path.DialerPathID.String, Enabled: path.Enabled,
		Visibility: path.Visibility, Managed: path.Managed, SortOrder: path.SortOrder,
		CreatedAt: path.CreatedAt, UpdatedAt: path.UpdatedAt,
	}
}

func resolveSelectedHost(node db.Node, hostID, proxyName string) (db.NodeHost, error) {
	for _, host := range node.Hosts {
		if host.ID != hostID {
			continue
		}
		if !host.Selected {
			return db.NodeHost{}, fmt.Errorf("host %q on node %q is not selected", host.ID, node.Name)
		}
		return host, nil
	}
	return db.NodeHost{}, fmt.Errorf("host %q does not belong to proxy %q's node %q", hostID, proxyName, node.Name)
}

func adminPathAccessFromDB(access db.PathAccess) adminPathAccess {
	return adminPathAccess{
		ID: access.ID, PathID: access.PathID, ProxyUserID: access.ProxyUserID,
		Enabled: access.Enabled, DeletedAt: nullString(access.DeletedAt),
		CreatedAt: access.CreatedAt, UpdatedAt: access.UpdatedAt,
	}
}
