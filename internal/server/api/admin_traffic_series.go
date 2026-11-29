package api

import (
	"net/http"
	"strings"

	"github.com/haoxin/boxfleet/internal/server/db"
)

const (
	adminTrafficSeriesDefaultLimit = 25
	adminTrafficSeriesMaxLimit     = 100
)

type adminTrafficSeriesResponse struct {
	Bucket        string             `json:"bucket"`
	OffsetMinutes int                `json:"offset_minutes"`
	Start         string             `json:"start"`
	End           string             `json:"end"`
	Group         string             `json:"group"`
	Series        []db.TrafficSeries `json:"series"`
	Truncated     bool               `json:"truncated"`
}

func adminTrafficSeriesHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		params, ok := parseSeriesParams(w, r)
		if !ok {
			return
		}
		group, ok := queryGroup(
			w, r,
			string(db.TrafficSeriesGroupTotal),
			string(db.TrafficSeriesGroupTotal),
			string(db.TrafficSeriesGroupUser),
			string(db.TrafficSeriesGroupNode),
		)
		if !ok {
			return
		}
		result, err := store.TrafficSeries(r.Context(), db.TrafficSeriesFilter{
			Start:         params.Start,
			End:           params.End,
			Bucket:        params.Bucket,
			OffsetMinutes: params.OffsetMinutes,
			Group:         db.TrafficSeriesGroup(group),
			UserName:      strings.TrimSpace(r.URL.Query().Get("user")),
			NodeName:      strings.TrimSpace(r.URL.Query().Get("node")),
			Limit:         queryBoundedLimit(r, adminTrafficSeriesDefaultLimit, adminTrafficSeriesMaxLimit),
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminTrafficSeriesResponse{
			Bucket:        string(params.Bucket),
			OffsetMinutes: params.OffsetMinutes,
			Start:         params.StartRFC3339(),
			End:           params.EndRFC3339(),
			Group:         group,
			Series:        result.Series,
			Truncated:     result.Truncated,
		})
	}
}
