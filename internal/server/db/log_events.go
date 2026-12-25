package db

import (
	"context"
	"database/sql"
	"strings"
	"unicode"
)

type LogEventFilter struct {
	NodeName string
	UserName string
	Action   string
	Search   string
	Service  string
	Category string
	Start    string
	End      string
	Limit    int64
	Offset   int64
}

type LogEventPage struct {
	Events []LogEventDetail `json:"events"`
	Total  int64            `json:"total"`
	Limit  int64            `json:"limit"`
	Offset int64            `json:"offset"`
}

type LogEventDetail struct {
	ID                string         `db:"id" json:"id"`
	EventTime         string         `db:"event_time" json:"event_time"`
	NodeID            string         `db:"node_id" json:"-"`
	NodeName          string         `db:"node_name" json:"node_name"`
	ProxyUserID       sql.NullString `db:"proxy_user_id" json:"-"`
	UserName          string         `db:"user_name" json:"user_name"`
	AuthName          string         `db:"auth_name" json:"auth_name"`
	SourceIp          string         `db:"source_ip" json:"source_ip"`
	TargetHost        string         `db:"target_host" json:"target_host"`
	TargetPort        int64          `db:"target_port" json:"target_port"`
	Action            string         `db:"action" json:"action"`
	RawMessage        string         `db:"raw_message" json:"raw_message"`
	Count             int64          `db:"count" json:"count"`
	AggregateKey      string         `db:"aggregate_key" json:"-"`
	WindowStart       string         `db:"window_start" json:"window_start"`
	WindowEnd         string         `db:"window_end" json:"window_end"`
	CreatedAt         string         `db:"created_at" json:"created_at"`
	Source            string         `db:"source" json:"source"`
	ConnectionID      string         `db:"connection_id" json:"connection_id"`
	StartedAt         *string        `db:"started_at" json:"started_at"`
	Domain            string         `db:"domain" json:"domain"`
	Network           string         `db:"network" json:"network"`
	IPVersion         *int64         `db:"ip_version" json:"ip_version"`
	Protocol          string         `db:"protocol" json:"protocol"`
	Inbound           string         `db:"inbound" json:"inbound"`
	InboundType       string         `db:"inbound_type" json:"inbound_type"`
	Rule              string         `db:"rule" json:"rule"`
	Outbound          string         `db:"outbound" json:"outbound"`
	OutboundType      string         `db:"outbound_type" json:"outbound_type"`
	Chain             string         `db:"chain" json:"chain"`
	UplinkBytes       *int64         `db:"uplink_bytes" json:"uplink_bytes"`
	DownlinkBytes     *int64         `db:"downlink_bytes" json:"downlink_bytes"`
	DurationMs        *int64         `db:"duration_ms_total" json:"duration_ms"`
	ConnectionsClosed *int64         `db:"connections_closed" json:"connections_closed"`
}

// logEventScope is LogEventFilter with node and user names already resolved to
// IDs. Every network-event read — the paged table, the bucketed series, the
// service breakdown — filters through this one shape so they cannot drift.
type logEventScope struct {
	NodeID             string
	UserID             string
	Action             string
	Search             string
	StartTime          string
	EndTime            string
	MatchedHosts       []string
	MatchedHostsActive bool
}

type logEventsPageParams struct {
	logEventScope
	Limit  int64
	Offset int64
}

// resolveLogEventScope translates filter names to IDs, surfacing an unknown
// node or user as an error rather than as a silently empty result.
func (db *DB) resolveLogEventScope(ctx context.Context, filter LogEventFilter) (logEventScope, error) {
	scope := logEventScope{
		Action:    strings.TrimSpace(filter.Action),
		Search:    strings.TrimSpace(filter.Search),
		StartTime: strings.TrimSpace(filter.Start),
		EndTime:   strings.TrimSpace(filter.End),
	}
	if strings.TrimSpace(filter.NodeName) != "" {
		node, err := db.GetNode(ctx, filter.NodeName)
		if err != nil {
			return logEventScope{}, err
		}
		scope.NodeID = node.ID
	}
	if strings.TrimSpace(filter.UserName) != "" {
		user, err := db.GetProxyUser(ctx, filter.UserName)
		if err != nil {
			return logEventScope{}, err
		}
		scope.UserID = user.ID
	}
	wantedService := strings.ToLower(strings.TrimSpace(filter.Service))
	wantedCategory := strings.ToLower(strings.TrimSpace(filter.Category))
	if wantedService != "" || wantedCategory != "" {
		hosts, _, err := db.networkEventHostCountsForScope(ctx, scope, networkEventHostScanCap)
		if err != nil {
			return logEventScope{}, err
		}
		catalog, err := db.serviceCatalog(ctx)
		if err != nil {
			return logEventScope{}, err
		}
		matched := make([]string, 0, 32)
		for _, h := range hosts {
			classified := catalog.Classify(h.Host)
			if wantedService != "" && strings.ToLower(classified.Service) != wantedService {
				continue
			}
			if wantedCategory != "" && strings.ToLower(classified.Category) != wantedCategory {
				continue
			}
			matched = append(matched, h.Host)
		}
		scope.MatchedHosts = matched
		scope.MatchedHostsActive = true
	}
	return scope, nil
}

// buildLogEventPredicates renders the shared FROM/WHERE fragments for a scope.
// The returned args are ordered to match the emitted clauses, so a caller
// appends its own trailing arguments after these.
func buildLogEventPredicates(scope logEventScope) (searchJoin string, where []string, args []any) {
	where = []string{"1 = 1"}
	args = make([]any, 0, 4)
	if scope.NodeID != "" {
		where = append(where, "e.node_id = ?")
		args = append(args, scope.NodeID)
	}
	if scope.UserID != "" {
		where = append(where, "e.proxy_user_id = ?")
		args = append(args, scope.UserID)
	}
	if scope.Action != "" {
		where = append(where, "e.action = ? COLLATE NOCASE")
		args = append(args, scope.Action)
	}
	if scope.Search != "" {
		tokens := strings.FieldsFunc(strings.TrimSpace(scope.Search), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r)
		})
		if len(tokens) == 0 {
			where = append(where, "0")
		} else {
			clauses := make([]string, 0, len(tokens))
			for _, token := range tokens {
				clauses = append(clauses, `(instr(lower(e.auth_name || ' ' || e.source_ip || ' ' || e.target_host || ' ' || e.target_port || ' ' || e.action || ' ' || COALESCE(e.network,'') || ' ' || COALESCE(e.protocol,'') || ' ' || COALESCE(e.domain,'') || ' ' || COALESCE(e.inbound,'') || ' ' || COALESCE(e.rule,'') || ' ' || COALESCE(e.outbound,'') || ' ' || COALESCE(e.chain,'')), lower(?)) > 0 OR e.node_id IN (SELECT id FROM nodes WHERE instr(lower(name), lower(?)) > 0) OR e.proxy_user_id IN (SELECT id FROM proxy_users WHERE instr(lower(name), lower(?)) > 0))`)
				args = append(args, token, token, token)
			}
			where = append(where, "("+strings.Join(clauses, " AND ")+")")
		}
	}
	if scope.StartTime != "" {
		where = append(where, "e.event_time >= strftime('%Y-%m-%dT%H:%M:%S', ?) AND julianday(e.event_time) >= julianday(?)")
		args = append(args, scope.StartTime, scope.StartTime)
	}
	if scope.EndTime != "" {
		where = append(where, "e.event_time < strftime('%Y-%m-%dT%H:%M:%S', ?, '+1 second') AND julianday(e.event_time) < julianday(?)")
		args = append(args, scope.EndTime, scope.EndTime)
	}
	if scope.MatchedHostsActive {
		if len(scope.MatchedHosts) == 0 {
			where = append(where, "0")
		} else {
			// Chunk IN lists to stay well below SQLite's bound variable limit.
			const chunkSize = 500
			chunks := make([]string, 0, (len(scope.MatchedHosts)+chunkSize-1)/chunkSize)
			for i := 0; i < len(scope.MatchedHosts); i += chunkSize {
				end := min(i+chunkSize, len(scope.MatchedHosts))
				part := scope.MatchedHosts[i:end]
				chunks = append(chunks, "lower(e.target_host) IN ("+strings.Repeat("?,", len(part)-1)+"?)")
				for _, h := range part {
					args = append(args, h)
				}
			}
			where = append(where, "("+strings.Join(chunks, " OR ")+")")
		}
	}
	return searchJoin, where, args
}

func (db *DB) ListLogEventsPage(ctx context.Context, filter LogEventFilter) (LogEventPage, error) {
	scope, err := db.resolveLogEventScope(ctx, filter)
	if err != nil {
		return LogEventPage{}, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	if db.eventStore != nil {
		nodeNames, userNames, err := db.loadIdentityMaps(ctx)
		if err != nil {
			return LogEventPage{}, err
		}
		total, rows, err := db.eventStore.ListLogEventsPage(ctx, logEventsPageParams{
			logEventScope: scope,
			Offset:        offset,
			Limit:         limit,
		}, nodeNames, userNames)
		if err != nil {
			return LogEventPage{}, err
		}
		return LogEventPage{
			Events: rows,
			Total:  total,
			Limit:  limit,
			Offset: offset,
		}, nil
	}
	total, rows, err := db.queryLogEventsPage(ctx, logEventsPageParams{
		logEventScope: scope,
		Offset:        offset,
		Limit:         limit,
	})
	if err != nil {
		return LogEventPage{}, err
	}
	return LogEventPage{
		Events: rows,
		Total:  total,
		Limit:  limit,
		Offset: offset,
	}, nil
}

func (db *DB) queryLogEventsPage(ctx context.Context, params logEventsPageParams) (int64, []LogEventDetail, error) {
	searchJoin, where, args := buildLogEventPredicates(params.logEventScope)
	whereSQL := strings.Join(where, " AND ")
	countQuery := `
SELECT COUNT(*)
FROM network_event_records e` + searchJoin + `
WHERE ` + whereSQL
	var total int64
	if err := db.sql.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return 0, nil, err
	}
	listArgs := append([]any{}, args...)
	listArgs = append(listArgs, params.Limit, params.Offset)
	listQuery := `
SELECT
  e.id,
  e.node_id,
  e.proxy_user_id,
  e.auth_name,
  e.source_ip,
  e.target_host,
  e.target_port,
  e.action,
  e.raw_message,
  e.count,
  e.aggregate_key,
  e.window_start,
  e.window_end,
  e.created_at,
  n.name AS node_name,
  COALESCE(u.name, '') AS user_name,
  e.event_time,
  e.source,
  COALESCE(e.connection_id, '') AS connection_id,
  e.started_at,
  COALESCE(e.domain, '') AS domain,
  COALESCE(e.network, '') AS network,
  e.ip_version,
  COALESCE(e.protocol, '') AS protocol,
  COALESCE(e.inbound, '') AS inbound,
  COALESCE(e.inbound_type, '') AS inbound_type,
  COALESCE(e.rule, '') AS rule,
  COALESCE(e.outbound, '') AS outbound,
  COALESCE(e.outbound_type, '') AS outbound_type,
  COALESCE(e.chain, '') AS chain,
  e.uplink_bytes,
  e.downlink_bytes,
  e.duration_ms_total,
  e.connections_closed
FROM network_event_records e
` + searchJoin + `
JOIN nodes n ON n.id = e.node_id
LEFT JOIN proxy_users u ON u.id = e.proxy_user_id
WHERE ` + whereSQL + `
ORDER BY e.event_time DESC, e.id DESC
LIMIT ?
OFFSET ?`
	rows := make([]LogEventDetail, 0)
	if err := db.sqlx.SelectContext(ctx, &rows, listQuery, listArgs...); err != nil {
		return 0, nil, err
	}
	return total, rows, nil
}
