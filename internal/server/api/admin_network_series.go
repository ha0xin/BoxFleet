package api

import (
	"net/http"
	"strings"

	"github.com/haoxin/boxfleet/internal/server/db"
)

// The network-event telemetry endpoints all count connections. log_events has
// no byte columns and traffic_usage_deltas has no host column, so nothing here
// is a volume: labelling any of these fields "traffic" would be a lie about the
// schema.
type adminNetworkEventSeriesResponse struct {
	Bucket        string                  `json:"bucket"`
	OffsetMinutes int                     `json:"offset_minutes"`
	Start         string                  `json:"start"`
	End           string                  `json:"end"`
	Group         string                  `json:"group"`
	Series        []db.NetworkEventSeries `json:"series"`
	Actions       []db.ActionCount        `json:"actions"`
	Truncated     bool                    `json:"truncated"`
}

type adminServiceUsageResponse struct {
	Start            string               `json:"start"`
	End              string               `json:"end"`
	Group            string               `json:"group"`
	Rows             []db.ServiceUsageRow `json:"rows"`
	Other            db.ServiceUsageRow   `json:"other"`
	TotalConnections int64                `json:"total_connections"`
	TotalHosts       int64                `json:"total_hosts"`
	Truncated        bool                 `json:"truncated"`
	CatalogVersion   string               `json:"catalog_version"`
}

func adminNetworkEventSeriesHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		params, ok := parseSeriesParams(w, r)
		if !ok {
			return
		}
		group, ok := queryGroup(w, r, "total", "total", "action", "node", "user")
		if !ok {
			return
		}
		filter, ok := networkEventScopeFilter(w, r)
		if !ok {
			return
		}
		filter.Start = params.StartRFC3339()
		filter.End = params.EndRFC3339()
		result, err := store.NetworkEventSeries(r.Context(), db.NetworkEventSeriesFilter{
			LogEventFilter: filter,
			Bucket:         params.Bucket,
			OffsetMinutes:  params.OffsetMinutes,
			Group:          db.NetworkEventSeriesGroup(group),
			Limit:          queryBoundedLimit(r, 25, 100),
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminNetworkEventSeriesResponse{
			Bucket:        string(params.Bucket),
			OffsetMinutes: params.OffsetMinutes,
			Start:         params.StartRFC3339(),
			End:           params.EndRFC3339(),
			Group:         group,
			Series:        result.Series,
			Actions:       result.Actions,
			Truncated:     result.Truncated,
		})
	}
}

func adminNetworkEventServicesHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		group, ok := queryGroup(w, r, "service", "service", "category")
		if !ok {
			return
		}
		filter, ok := networkEventScopeFilter(w, r)
		if !ok {
			return
		}
		showAll := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("all")), "true")
		result, err := store.NetworkEventServiceUsageWithOptions(r.Context(), filter, db.ServiceUsageGroup(group), db.ServiceUsageOptions{
			Limit: queryBoundedLimit(r, 20, 100),
			All:   showAll,
			Query: strings.TrimSpace(r.URL.Query().Get("q")),
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminServiceUsageResponse{
			Start:            filter.Start,
			End:              filter.End,
			Group:            group,
			Rows:             result.Rows,
			Other:            result.Other,
			TotalConnections: result.TotalConnections,
			TotalHosts:       result.TotalHosts,
			Truncated:        result.Truncated,
			CatalogVersion:   result.CatalogVersion,
		})
	}
}

func adminNetworkEventCatalogHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		catalog, err := store.NetworkEventServiceCatalog(r.Context())
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, catalog)
	}
}

func adminNetworkEventHostsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		filter, ok := networkEventScopeFilter(w, r)
		if !ok {
			return
		}
		page, err := store.NetworkEventHostUsage(
			r.Context(),
			filter,
			strings.TrimSpace(r.URL.Query().Get("service")),
			queryBoundedLimit(r, 50, 500),
			queryOffset(r),
		)
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, page)
	}
}

func adminActiveConnectionsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := store.ListActiveConnections(r.Context(), db.ActiveConnectionFilter{
			NodeName: strings.TrimSpace(r.URL.Query().Get("node")),
			UserName: strings.TrimSpace(r.URL.Query().Get("user")),
			Search:   strings.TrimSpace(r.URL.Query().Get("search")),
			Service:  strings.TrimSpace(r.URL.Query().Get("service")),
			Category: strings.TrimSpace(r.URL.Query().Get("category")),
			Limit:    queryBoundedLimit(r, 200, 1000),
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, page)
	}
}

// networkEventScopeFilter reads the filters the /network-events table endpoint
// reads, with byte-identical semantics. The series endpoint overwrites Start
// and End afterwards because a zero-filled series requires both; the service
// and host breakdowns leave them optional, matching the table.
func networkEventScopeFilter(w http.ResponseWriter, r *http.Request) (db.LogEventFilter, bool) {
	start, ok := queryOptionalTime(w, r, "start")
	if !ok {
		return db.LogEventFilter{}, false
	}
	end, ok := queryOptionalTime(w, r, "end")
	if !ok {
		return db.LogEventFilter{}, false
	}
	return db.LogEventFilter{
		NodeName: strings.TrimSpace(r.URL.Query().Get("node")),
		UserName: strings.TrimSpace(r.URL.Query().Get("user")),
		Action:   strings.TrimSpace(r.URL.Query().Get("action")),
		Search:   strings.TrimSpace(r.URL.Query().Get("search")),
		Service:  strings.TrimSpace(r.URL.Query().Get("service")),
		Category: strings.TrimSpace(r.URL.Query().Get("category")),
		Start:    start,
		End:      end,
	}, true
}
