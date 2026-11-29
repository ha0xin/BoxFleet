package api

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/haoxin/boxfleet/internal/server/db"
)

type adminNetworkEvent struct {
	EventTime         string  `json:"event_time"`
	ID                string  `json:"id"`
	Source            string  `json:"source"`
	ConnectionID      string  `json:"connection_id"`
	StartedAt         *string `json:"started_at"`
	Domain            string  `json:"domain"`
	Network           string  `json:"network"`
	IPVersion         *int64  `json:"ip_version"`
	Protocol          string  `json:"protocol"`
	Inbound           string  `json:"inbound"`
	InboundType       string  `json:"inbound_type"`
	Rule              string  `json:"rule"`
	Outbound          string  `json:"outbound"`
	OutboundType      string  `json:"outbound_type"`
	Chain             string  `json:"chain"`
	UplinkBytes       *int64  `json:"uplink_bytes"`
	DownlinkBytes     *int64  `json:"downlink_bytes"`
	DurationMs        *int64  `json:"duration_ms"`
	ConnectionsClosed *int64  `json:"connections_closed"`
	NodeName          string  `json:"node_name"`
	UserName          string  `json:"user_name"`
	AuthName          string  `json:"auth_name"`
	SourceIP          string  `json:"source_ip"`
	TargetHost        string  `json:"target_host"`
	TargetPort        int64   `json:"target_port"`
	Action            string  `json:"action"`
	RawMessage        string  `json:"raw_message"`
	Count             int64   `json:"count"`
	WindowStart       string  `json:"window_start"`
	WindowEnd         string  `json:"window_end"`
	CreatedAt         string  `json:"created_at"`
}

type adminNetworkEventsResponse struct {
	Events []adminNetworkEvent `json:"events"`
	Total  int64               `json:"total"`
	Limit  int64               `json:"limit"`
	Offset int64               `json:"offset"`
}

func adminNetworkEventsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start, ok := queryOptionalTime(w, r, "start")
		if !ok {
			return
		}
		end, ok := queryOptionalTime(w, r, "end")
		if !ok {
			return
		}
		page, err := store.ListLogEventsPage(r.Context(), db.LogEventFilter{
			NodeName: strings.TrimSpace(r.URL.Query().Get("node")),
			UserName: strings.TrimSpace(r.URL.Query().Get("user")),
			Action:   strings.TrimSpace(r.URL.Query().Get("action")),
			Search:   strings.TrimSpace(r.URL.Query().Get("search")),
			Start:    start,
			End:      end,
			Limit:    queryLimit(r, 100),
			Offset:   queryOffset(r),
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminNetworkEventsResponse{
			Events: adminNetworkEventDetails(page.Events),
			Total:  page.Total,
			Limit:  page.Limit,
			Offset: page.Offset,
		})
	}
}

func adminNodeNetworkEventsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := store.ListLogEventsPage(r.Context(), db.LogEventFilter{
			NodeName: chi.URLParam(r, "node"),
			Limit:    queryLimit(r, 100),
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminNetworkEventDetails(page.Events))
	}
}

func adminUserNetworkEventsHandler(store *db.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, err := store.ListLogEventsPage(r.Context(), db.LogEventFilter{
			UserName: chi.URLParam(r, "user"),
			Limit:    queryLimit(r, 100),
		})
		if err != nil {
			writeAdminError(w, err)
			return
		}
		writeJSON(w, adminNetworkEventDetails(page.Events))
	}
}

func adminNetworkEventDetails(events []db.LogEventDetail) []adminNetworkEvent {
	out := make([]adminNetworkEvent, 0, len(events))
	for _, event := range events {
		out = append(out, adminNetworkEvent{
			EventTime:         event.EventTime,
			ID:                event.ID,
			Source:            event.Source,
			ConnectionID:      event.ConnectionID,
			StartedAt:         event.StartedAt,
			Domain:            event.Domain,
			Network:           event.Network,
			IPVersion:         event.IPVersion,
			Protocol:          event.Protocol,
			Inbound:           event.Inbound,
			InboundType:       event.InboundType,
			Rule:              event.Rule,
			Outbound:          event.Outbound,
			OutboundType:      event.OutboundType,
			Chain:             event.Chain,
			UplinkBytes:       event.UplinkBytes,
			DownlinkBytes:     event.DownlinkBytes,
			DurationMs:        event.DurationMs,
			ConnectionsClosed: event.ConnectionsClosed,
			NodeName:          event.NodeName,
			UserName:          event.UserName,
			AuthName:          event.AuthName,
			SourceIP:          event.SourceIp,
			TargetHost:        event.TargetHost,
			TargetPort:        event.TargetPort,
			Action:            event.Action,
			RawMessage:        event.RawMessage,
			Count:             event.Count,
			WindowStart:       event.WindowStart,
			WindowEnd:         event.WindowEnd,
			CreatedAt:         event.CreatedAt,
		})
	}
	return out
}
