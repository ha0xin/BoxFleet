package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/haoxin/boxfleet/internal/server/db"
	"github.com/haoxin/boxfleet/internal/server/render"
)

type adminUsersPage struct {
	Users  []adminUserRow `json:"users"`
	Total  int64          `json:"total"`
	Limit  int64          `json:"limit"`
	Offset int64          `json:"offset"`
}

// adminUserRow embeds adminUser so a paged row stays a superset of the unpaged
// list the overview renders, and adds only what a paged table cannot derive on
// its own: the status the server filtered and sorted on, and the traffic totals
// that would otherwise cost a full-inventory request alongside every page.
type adminUserRow struct {
	adminUser
	EffectiveStatus string               `json:"effective_status"`
	Traffic         adminTrafficDirected `json:"traffic"`
}

type adminUser struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	DisplayName      string `json:"display_name"`
	Status           string `json:"status"`
	GlobalQuotaBytes int64  `json:"global_quota_bytes"`
	ExpireAt         string `json:"expire_at"`
	ProxyCount       int    `json:"proxy_count"`
	DeletedAt        string `json:"deleted_at"`
}

type adminProxyCredential struct {
	ID                string   `json:"id"`
	UserName          string   `json:"user_name"`
	NodeName          string   `json:"node_name"`
	ProxyName         string   `json:"proxy_name"`
	Protocol          string   `json:"protocol"`
	Listen            string   `json:"listen"`
	ListenPort        int      `json:"listen_port"`
	Transport         string   `json:"transport"`
	AuthName          string   `json:"auth_name"`
	Enabled           bool     `json:"enabled"`
	QuotaBytes        int64    `json:"quota_bytes"`
	TrafficMultiplier *float64 `json:"traffic_multiplier,omitempty"`
	ProxyMultiplier   float64  `json:"proxy_multiplier"`
	CreatedAt         string   `json:"created_at"`
	UpdatedAt         string   `json:"updated_at"`
	DeletedAt         string   `json:"deleted_at"`
}

type adminUserTraffic struct {
	UserName      string `json:"user_name"`
	Direction     string `json:"direction"`
	RawBytes      int64  `json:"raw_bytes"`
	BillableBytes int64  `json:"billable_bytes"`
}

type adminUserPayload struct {
	Name             string `json:"name"`
	DisplayName      string `json:"display_name"`
	GlobalQuotaBytes *int64 `json:"global_quota_bytes"`
	ExpireAt         string `json:"expire_at"`
}

type adminUserPatchPayload struct {
	// Omitted (null) fields are left unchanged.
	DisplayName      *string `json:"display_name"`
	Status           *string `json:"status"`
	GlobalQuotaBytes *int64  `json:"global_quota_bytes"`
	ExpireAt         *string `json:"expire_at"`
}

type adminIssueAccessPayload struct {
	NodeName  string `json:"node_name"`
	ProxyName string `json:"proxy_name"`
}

func adminUsersHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if adminPageRequested(r) {
			page, err := store.ListUsersPage(r.Context(), db.UserFilter{
				Search:    strings.TrimSpace(r.URL.Query().Get("search")),
				Status:    strings.TrimSpace(r.URL.Query().Get("status")),
				Deleted:   deletedFilter(r),
				Sort:      strings.TrimSpace(r.URL.Query().Get("sort")),
				Direction: strings.TrimSpace(r.URL.Query().Get("direction")),
				Limit:     queryLimit(r, 50),
				Offset:    queryOffset(r),
			})
			if err != nil {
				writeAdminError(w, err)
				return
			}
			writeJSON(w, adminUsersPage{
				Users:  adminUserRows(page.Users),
				Total:  page.Total,
				Limit:  page.Limit,
				Offset: page.Offset,
			})
			return
		}
		users, err := listAdminUsers(r, store)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, users)
	}
}

func adminCreateUserHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var payload adminUserPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		quota := int64(0)
		if payload.GlobalQuotaBytes != nil {
			quota = *payload.GlobalQuotaBytes
		}
		user, err := store.CreateProxyUser(r.Context(), db.CreateProxyUserParams{
			Name:             payload.Name,
			DisplayName:      payload.DisplayName,
			GlobalQuotaBytes: quota,
			ExpireAt:         payload.ExpireAt,
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminUser{
			ID:               user.ID,
			Name:             user.Name,
			DisplayName:      user.DisplayName,
			Status:           user.Status,
			GlobalQuotaBytes: user.GlobalQuotaBytes,
			ExpireAt:         nullString(user.ExpireAt),
			ProxyCount:       0,
		})
	}
}

func adminUpdateUserHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var payload adminUserPatchPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		name := chi.URLParam(r, "user")
		user, err := store.UpdateProxyUser(r.Context(), name, db.UpdateProxyUserParams{
			DisplayName:      payload.DisplayName,
			Status:           payload.Status,
			GlobalQuotaBytes: payload.GlobalQuotaBytes,
			ExpireAt:         payload.ExpireAt,
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		accesses, err := store.ListActivePathAccessesByUser(r.Context(), name)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminUser{
			ID:               user.ID,
			Name:             user.Name,
			DisplayName:      user.DisplayName,
			Status:           user.Status,
			GlobalQuotaBytes: user.GlobalQuotaBytes,
			ExpireAt:         nullString(user.ExpireAt),
			ProxyCount:       len(accesses),
		})
	}
}

func adminDeleteUserHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := store.SoftDeleteProxyUser(r.Context(), chi.URLParam(r, "user"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminUser{
			ID:               user.ID,
			Name:             user.Name,
			DisplayName:      user.DisplayName,
			Status:           user.Status,
			GlobalQuotaBytes: user.GlobalQuotaBytes,
			ExpireAt:         nullString(user.ExpireAt),
			DeletedAt:        nullString(user.DeletedAt),
		})
	}
}

func adminRestoreUserHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, err := store.RestoreProxyUser(r.Context(), chi.URLParam(r, "user"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		accesses, err := store.ListActivePathAccessesByUser(r.Context(), user.Name)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminUser{
			ID:               user.ID,
			Name:             user.Name,
			DisplayName:      user.DisplayName,
			Status:           user.Status,
			GlobalQuotaBytes: user.GlobalQuotaBytes,
			ExpireAt:         nullString(user.ExpireAt),
			ProxyCount:       len(accesses),
		})
	}
}

func adminUserProxiesHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		accesses, err := store.ListProxyCredentialsByUser(r.Context(), chi.URLParam(r, "user"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminProxyCredentials(accesses))
	}
}

func adminIssueUserProxyCredentialHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var payload adminIssueAccessPayload
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		userName := chi.URLParam(r, "user")
		if _, err := store.BindUserToNode(r.Context(), userName, payload.NodeName); err != nil {
			writeAdminError(w, err)
			return
		}
		params := db.IssueCredentialParams{
			UserName:  userName,
			NodeName:  payload.NodeName,
			ProxyName: payload.ProxyName,
		}
		proxy, err := store.GetProxy(r.Context(), payload.NodeName, payload.ProxyName)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		var access db.ProxyCredential
		switch proxy.Protocol {
		case db.ProtocolVLESSReality:
			access, err = store.IssueVLESSRealityAccess(r.Context(), params)
		case db.ProtocolShadowsocks2022:
			access, err = store.IssueShadowsocks2022Access(r.Context(), params)
		default:
			err = fmt.Errorf("proxy protocol %s does not support credentials", proxy.Protocol)
		}
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminProxyCredentials([]db.ProxyCredential{access})[0])
	}
}

func adminDeleteUserProxyCredentialHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		access, err := store.SoftDeleteProxyCredential(
			r.Context(),
			chi.URLParam(r, "user"),
			chi.URLParam(r, "node"),
			chi.URLParam(r, "proxy"),
		)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminProxyCredentials([]db.ProxyCredential{access})[0])
	}
}

func adminUserNodeInfoHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeName := strings.TrimSpace(r.URL.Query().Get("node"))
		raw, err := render.RenderNodeInfo(r.Context(), store, chi.URLParam(r, "user"), nodeName)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
		_, _ = w.Write([]byte("\n"))
	}
}

func adminUserConnectionInfoHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		info, err := render.ConnectionInfoForUser(r.Context(), store, chi.URLParam(r, "user"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, info)
	}
}

func adminUserTrafficHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := store.SumTrafficByUser(r.Context(), chi.URLParam(r, "user"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminTrafficRows(rows))
	}
}

func adminTrafficUsersHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := listAdminTraffic(r, store)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, rows)
	}
}

func adminRotateUserCredentialsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		count, err := store.RotateUserCredentials(r.Context(), chi.URLParam(r, "user"))
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, map[string]int{"rotated": count})
	}
}

func listAdminUsers(r *http.Request, store *db.DB) ([]adminUser, error) {
	var users []db.ProxyUserWithProxyCount
	var err error
	if deletedFilter(r) == "only" {
		users, err = store.ListDeletedProxyUsersWithProxyCounts(r.Context())
	} else {
		users, err = store.ListProxyUsersWithProxyCounts(r.Context())
	}
	if err != nil {
		return nil, err
	}
	out := make([]adminUser, 0, len(users))
	for _, user := range users {
		out = append(out, adminUser{
			ID:               user.ID,
			Name:             user.Name,
			DisplayName:      user.DisplayName,
			Status:           user.Status,
			GlobalQuotaBytes: user.GlobalQuotaBytes,
			ExpireAt:         nullString(user.ExpireAt),
			ProxyCount:       int(user.ProxyCount),
			DeletedAt:        nullString(user.DeletedAt),
		})
	}
	return out, nil
}

func adminUserRows(rows []db.ProxyUserPageRow) []adminUserRow {
	out := make([]adminUserRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, adminUserRow{
			adminUser: adminUser{
				ID:               row.ID,
				Name:             row.Name,
				DisplayName:      row.DisplayName,
				Status:           row.Status,
				GlobalQuotaBytes: row.GlobalQuotaBytes,
				ExpireAt:         nullString(row.ExpireAt),
				ProxyCount:       int(row.ProxyCount),
				DeletedAt:        nullString(row.DeletedAt),
			},
			EffectiveStatus: row.EffectiveStatus,
			Traffic: adminTrafficDirected{
				UplinkRawBytes:        row.UplinkRawBytes,
				UplinkBillableBytes:   row.UplinkBillableBytes,
				DownlinkRawBytes:      row.DownlinkRawBytes,
				DownlinkBillableBytes: row.DownlinkBillableBytes,
			},
		})
	}
	return out
}

func listAdminTraffic(r *http.Request, store *db.DB) ([]adminUserTraffic, error) {
	rows, err := store.SumTrafficByAllUsers(r.Context())
	if err != nil {
		return nil, err
	}
	return adminTrafficRows(rows), nil
}

func adminTrafficRows(rows []db.TrafficSummary) []adminUserTraffic {
	out := make([]adminUserTraffic, 0, len(rows))
	for _, row := range rows {
		out = append(out, adminUserTraffic{
			UserName:      row.UserName,
			Direction:     row.Direction,
			RawBytes:      row.RawBytes,
			BillableBytes: row.BillableBytes,
		})
	}
	return out
}

func adminProxyCredentials(accesses []db.ProxyCredential) []adminProxyCredential {
	out := make([]adminProxyCredential, 0, len(accesses))
	for _, access := range accesses {
		var multiplier *float64
		if access.TrafficMultiplier.Valid {
			value := access.TrafficMultiplier.Float64
			multiplier = &value
		}
		out = append(out, adminProxyCredential{
			ID:                access.ID,
			UserName:          access.ProxyUserName,
			NodeName:          access.NodeName,
			ProxyName:         access.ProxyName,
			Protocol:          access.Protocol,
			Listen:            access.Listen,
			ListenPort:        access.ListenPort,
			Transport:         access.Transport,
			AuthName:          access.AuthName,
			Enabled:           access.Enabled,
			QuotaBytes:        access.QuotaBytes,
			TrafficMultiplier: multiplier,
			ProxyMultiplier:   access.ProxyTrafficMultiplier,
			CreatedAt:         access.CreatedAt,
			UpdatedAt:         access.UpdatedAt,
			DeletedAt:         nullString(access.DeletedAt),
		})
	}
	return out
}
