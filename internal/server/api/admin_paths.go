package api

import (
	"context"
	"encoding/json"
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
		paths, err := store.ListPathsForAdmin(r.Context())
		if err != nil {
			writeAdminError(w, err)
			return
		}
		out := make([]adminPath, 0, len(paths))
		for _, path := range paths {
			item, err := adminPathFromDB(r.Context(), store, path)
			if err != nil {
				writeAdminError(w, err)
				return
			}
			out = append(out, item)
		}
		writeJSON(w, out)
	}
}

func adminCreatePathHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var payload adminPathPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		endpoint, err := store.EnsureEndpoint(r.Context(), payload.ProxyID, payload.HostID)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		enabled := true
		if payload.Enabled != nil {
			enabled = *payload.Enabled
		}
		path, err := store.CreatePath(r.Context(), db.CreatePathParams{
			Name: payload.Name, DisplayName: payload.DisplayName, EndpointID: endpoint.ID,
			DialerPathID: payload.DialerPathID, Enabled: enabled,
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
		var payload adminPathPatchPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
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
			Name:         stringPointerValue(payload.Name, existing.Name),
			DisplayName:  stringPointerValue(payload.DisplayName, existing.DisplayName),
			EndpointID:   endpointID,
			DialerPathID: stringPointerValue(payload.DialerPathID, existing.DialerPathID.String),
			Enabled:      boolPointerValue(payload.Enabled, existing.Enabled),
			Visibility:   stringPointerValue(payload.Visibility, existing.Visibility),
			Managed:      existing.Managed,
			SortOrder:    intPointerValue(payload.SortOrder, existing.SortOrder),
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
		var payload struct {
			PathID string `json:"path_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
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
	return adminPath{
		ID: path.ID, Name: path.Name, DisplayName: path.DisplayName,
		EndpointID: endpoint.ID, ProxyID: proxy.ID, ProxyName: proxy.Name,
		NodeName: proxy.NodeName, HostID: host.ID, Host: host.Host, HostTag: host.Tag,
		DialerPathID: path.DialerPathID.String, Enabled: path.Enabled,
		Visibility: path.Visibility, Managed: path.Managed, SortOrder: path.SortOrder,
		CreatedAt: path.CreatedAt, UpdatedAt: path.UpdatedAt,
	}, nil
}

func adminPathAccessFromDB(access db.PathAccess) adminPathAccess {
	return adminPathAccess{
		ID: access.ID, PathID: access.PathID, ProxyUserID: access.ProxyUserID,
		Enabled: access.Enabled, DeletedAt: nullString(access.DeletedAt),
		CreatedAt: access.CreatedAt, UpdatedAt: access.UpdatedAt,
	}
}
