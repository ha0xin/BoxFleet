package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/haoxin/boxfleet/internal/model"
)

// TrafficMinuteRow is one minute-bucketed traffic contribution inserted into
// ClickHouse's SummingMergeTree table.
type TrafficMinuteRow struct {
	BucketMinute        time.Time
	NodeID              string
	ProxyUserID         string
	ProxyID             string
	UplinkRawBytes      int64
	UplinkBillableBytes int64
	DownlinkRawBytes    int64
	DownlinkBillableBytes int64
}

// ConnectionEventStore is the pluggable columnar backend for network/connection
// and minutely traffic telemetry. When nil on *DB, all reads and writes fall
// back to SQLite.
type ConnectionEventStore interface {
	InsertConnectionEvents(ctx context.Context, rows []ConnectionEventRow) error
	ListLogEventsPage(ctx context.Context, params logEventsPageParams, nodeNames, userNames map[string]string) (int64, []LogEventDetail, error)
	NetworkEventSeries(ctx context.Context, scope logEventScope, group NetworkEventSeriesGroup, bucket Bucket, offsetMinutes int, start, end time.Time, limit int64, nodeNames, userNames map[string]string) (NetworkEventSeriesResult, error)
	NetworkEventHostCounts(ctx context.Context, scope logEventScope, limit int64, nodeNames, userNames map[string]string) ([]HostCount, bool, error)
	InsertTrafficMinutes(ctx context.Context, rows []TrafficMinuteRow) error
	InsertNodeNetworkTrafficMinutes(ctx context.Context, rows []NodeNetworkTrafficMinuteRow) error
	SumNodeNICTraffic(ctx context.Context, windows map[string]NodeTrafficWindow) (map[string]NodeNICRangeSummary, error)
	SumNodeSingBoxTraffic(ctx context.Context, windows map[string]NodeTrafficWindow) (map[string]NodeSingBoxRangeSummary, error)
	InsertNodeSystemMetrics(ctx context.Context, nodeID string, observedAt time.Time, report SystemMetricsReport) error
	NodeSystemMetricsSeries(ctx context.Context, nodeID string, start, end time.Time, bucketSeconds int64) ([]NodeMetricsPoint, error)
	TrafficSeries(ctx context.Context, filter TrafficSeriesFilter, scope trafficSeriesScope, deletedUserIDs []string, nodeNames, userNames map[string]string) (TrafficSeriesResult, error)
	SetRetentionDays(ctx context.Context, days int64) error
	Close() error
}

// ClickHouseEventStore persists finalized connection events in a MergeTree
// table partitioned by day with native TTL expiration.
type ClickHouseEventStore struct {
	conn driver.Conn
}

// OpenClickHouseEventStore connects to ClickHouse using a standard DSN (e.g.
// "clickhouse://default@clickhouse:9000/boxfleet"), ensures the database and
// MergeTree schema exist, and verifies connectivity.
func OpenClickHouseEventStore(ctx context.Context, dsn string, retentionDays int64) (*ClickHouseEventStore, error) {
	opts, err := clickhouse.ParseDSN(strings.TrimSpace(dsn))
	if err != nil {
		return nil, fmt.Errorf("parse clickhouse dsn: %w", err)
	}
	if opts.DialTimeout == 0 {
		opts.DialTimeout = 5 * time.Second
	}
	if opts.MaxOpenConns == 0 {
		opts.MaxOpenConns = 8
	}
	if opts.MaxIdleConns == 0 {
		opts.MaxIdleConns = 4
	}
	if opts.Compression == nil {
		opts.Compression = &clickhouse.Compression{Method: clickhouse.CompressionLZ4}
	}

	// Ensure target database exists before opening a database-scoped pool.
	dbName := strings.TrimSpace(opts.Auth.Database)
	if dbName != "" && dbName != "default" {
		if err := ensureClickHouseDatabase(ctx, opts, dbName); err != nil {
			return nil, err
		}
	}

	conn, err := clickhouse.Open(opts)
	if err != nil {
		return nil, fmt.Errorf("open clickhouse: %w", err)
	}
	if err := conn.Ping(ctx); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ping clickhouse: %w", err)
	}
	ch := &ClickHouseEventStore{conn: conn}
	if err := ch.ensureSchema(ctx, retentionDays); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return ch, nil
}

func ensureClickHouseDatabase(ctx context.Context, baseOpts *clickhouse.Options, dbName string) error {
	if !isSafeClickHouseIdent(dbName) {
		return fmt.Errorf("invalid clickhouse database name %q", dbName)
	}
	adminOpts := *baseOpts
	adminOpts.Auth.Database = "default"
	adminConn, err := clickhouse.Open(&adminOpts)
	if err != nil {
		return fmt.Errorf("open clickhouse default database: %w", err)
	}
	defer func() { _ = adminConn.Close() }()
	if err := adminConn.Exec(ctx, "CREATE DATABASE IF NOT EXISTS `"+dbName+"`"); err != nil {
		return fmt.Errorf("create clickhouse database %q: %w", dbName, err)
	}
	return nil
}

func isSafeClickHouseIdent(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			continue
		}
		return false
	}
	return true
}

func (c *ClickHouseEventStore) ensureSchema(ctx context.Context, retentionDays int64) error {
	if retentionDays <= 0 || retentionDays > MaxConnectionEventRetentionDays {
		retentionDays = DefaultConnectionEventRetentionDays
	}
	ddl := fmt.Sprintf(`
CREATE TABLE IF NOT EXISTS connection_events (
    id                 String,
    event_time         DateTime64(3, 'UTC'),
    node_id            LowCardinality(String),
    node_name          LowCardinality(String),
    proxy_user_id      LowCardinality(String),
    user_name          LowCardinality(String),
    auth_name          LowCardinality(String),
    source_ip          String,
    target_host        String,
    target_host_lower  String MATERIALIZED lowerUTF8(target_host),
    target_port        UInt16,
    domain             String,
    network            LowCardinality(String),
    ip_version         UInt8,
    protocol           LowCardinality(String),
    inbound            LowCardinality(String),
    inbound_type       LowCardinality(String),
    rule               LowCardinality(String),
    outbound           LowCardinality(String),
    outbound_type      LowCardinality(String),
    chain              String,
    connection_id      String,
    connections_opened UInt32,
    connections_closed UInt32,
    uplink_bytes       UInt64,
    downlink_bytes     UInt64,
    duration_ms_total  UInt64,
    window_start       DateTime64(3, 'UTC'),
    window_end         DateTime64(3, 'UTC'),
    created_at         DateTime64(3, 'UTC')
) ENGINE = MergeTree()
PARTITION BY toYYYYMMDD(event_time)
ORDER BY (node_id, proxy_user_id, event_time, id)
TTL toDateTime(event_time) + INTERVAL %d DAY DELETE
SETTINGS index_granularity = 8192`, retentionDays)
	if err := c.conn.Exec(ctx, ddl); err != nil {
		return err
	}
	trafficDDL := `
CREATE TABLE IF NOT EXISTS traffic_usage_minutely (
    bucket_minute         DateTime('UTC'),
    node_id               LowCardinality(String),
    proxy_user_id         LowCardinality(String),
    proxy_id              LowCardinality(String),
    uplink_raw_bytes      UInt64,
    uplink_billable_bytes UInt64,
    downlink_raw_bytes    UInt64,
    downlink_billable_bytes UInt64
) ENGINE = SummingMergeTree((uplink_raw_bytes, uplink_billable_bytes, downlink_raw_bytes, downlink_billable_bytes))
PARTITION BY toYYYYMM(bucket_minute)
ORDER BY (bucket_minute, node_id, proxy_user_id, proxy_id)
SETTINGS index_granularity = 8192`
	if err := c.conn.Exec(ctx, trafficDDL); err != nil {
		return err
	}
	nodeNetDDL := `
CREATE TABLE IF NOT EXISTS node_network_traffic_minutely (
    bucket_minute DateTime('UTC'),
    node_id       LowCardinality(String),
    rx_bytes      UInt64,
    tx_bytes      UInt64
) ENGINE = SummingMergeTree((rx_bytes, tx_bytes))
PARTITION BY toYYYYMM(bucket_minute)
ORDER BY (bucket_minute, node_id)
SETTINGS index_granularity = 8192`
	if err := c.conn.Exec(ctx, nodeNetDDL); err != nil {
		return err
	}
	metricsDDL := `
CREATE TABLE IF NOT EXISTS node_system_metrics (
    observed_at          DateTime('UTC'),
    node_id              LowCardinality(String),
    cpu_percent          Float32,
    mem_used_bytes       UInt64,
    mem_total_bytes      UInt64,
    swap_used_bytes      UInt64,
    disk_used_bytes      UInt64,
    disk_total_bytes     UInt64,
    load1                Float32,
    net_rx_bytes_per_sec Float64,
    net_tx_bytes_per_sec Float64,
    tcp_connections      UInt32,
    udp_connections      UInt32,
    sing_box_rss_bytes   UInt64,
    sing_box_fds         UInt32
) ENGINE = MergeTree()
PARTITION BY toYYYYMM(observed_at)
ORDER BY (node_id, observed_at)
TTL observed_at + INTERVAL 30 DAY DELETE
SETTINGS index_granularity = 8192`
	return c.conn.Exec(ctx, metricsDDL)
}

func (c *ClickHouseEventStore) SetRetentionDays(ctx context.Context, days int64) error {
	if err := validateConnectionEventRetentionDays(days); err != nil {
		return err
	}
	return c.conn.Exec(ctx, fmt.Sprintf("ALTER TABLE connection_events MODIFY TTL toDateTime(event_time) + INTERVAL %d DAY DELETE", days))
}

func (c *ClickHouseEventStore) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *ClickHouseEventStore) InsertConnectionEvents(ctx context.Context, rows []ConnectionEventRow) error {
	if len(rows) == 0 {
		return nil
	}
	batch, err := c.conn.PrepareBatch(ctx, `INSERT INTO connection_events (
		id, event_time, node_id, node_name, proxy_user_id, user_name, auth_name,
		source_ip, target_host, target_port, domain, network, ip_version, protocol,
		inbound, inbound_type, rule, outbound, outbound_type, chain, connection_id,
		connections_opened, connections_closed, uplink_bytes, downlink_bytes,
		duration_ms_total, window_start, window_end, created_at
	)`)
	if err != nil {
		return fmt.Errorf("prepare clickhouse batch: %w", err)
	}
	for _, r := range rows {
		port := uint16(max(0, min(r.TargetPort, 65535)))
		ipVer := uint8(max(0, min(r.IPVersion, 255)))
		opened := uint32(max(0, r.ConnectionsOpened))
		closed := uint32(max(0, r.ConnectionsClosed))
		up := uint64(max(0, r.UplinkBytes))
		down := uint64(max(0, r.DownlinkBytes))
		dur := uint64(max(0, r.DurationMsTotal))
		if err := batch.Append(
			r.ID,
			r.EventTime.UTC(),
			r.NodeID,
			r.NodeName,
			r.ProxyUserID,
			r.UserName,
			r.AuthName,
			r.SourceIP,
			r.TargetHost,
			port,
			r.Domain,
			r.Network,
			ipVer,
			r.Protocol,
			r.Inbound,
			r.InboundType,
			r.Rule,
			r.Outbound,
			r.OutboundType,
			r.Chain,
			r.ConnectionID,
			opened,
			closed,
			up,
			down,
			dur,
			r.WindowStart.UTC(),
			r.WindowEnd.UTC(),
			r.CreatedAt.UTC(),
		); err != nil {
			return fmt.Errorf("append clickhouse row: %w", err)
		}
	}
	return batch.Send()
}

func buildClickHousePredicates(scope logEventScope, nodeNames, userNames map[string]string) (where []string, args []any, impossible bool) {
	where = []string{"1 = 1"}
	args = make([]any, 0, 8)
	if scope.NodeID != "" {
		where = append(where, "node_id = ?")
		args = append(args, scope.NodeID)
	}
	if scope.UserID != "" {
		where = append(where, "proxy_user_id = ?")
		args = append(args, scope.UserID)
	}
	if scope.Action != "" && !strings.EqualFold(scope.Action, "connect") {
		return nil, nil, true
	}
	if scope.Search != "" {
		tokens := tokenizeSearch(scope.Search)
		if len(tokens) == 0 {
			return nil, nil, true
		}
		for _, tok := range tokens {
			var orClauses []string
			orClauses = append(orClauses, "positionCaseInsensitiveUTF8(concatWithSeparator(' ', auth_name, source_ip, target_host, toString(target_port), 'connect', network, protocol, domain, inbound, rule, outbound, chain, node_name, user_name), ?) > 0")
			args = append(args, tok)

			if matchedNodeIDs := matchingIDsByToken(nodeNames, tok); len(matchedNodeIDs) > 0 {
				orClauses = append(orClauses, "node_id IN (?)")
				args = append(args, matchedNodeIDs)
			}
			if matchedUserIDs := matchingIDsByToken(userNames, tok); len(matchedUserIDs) > 0 {
				orClauses = append(orClauses, "proxy_user_id IN (?)")
				args = append(args, matchedUserIDs)
			}
			where = append(where, "("+strings.Join(orClauses, " OR ")+")")
		}
	}
	if scope.StartTime != "" {
		if t, err := time.Parse(time.RFC3339Nano, scope.StartTime); err == nil {
			where = append(where, "event_time >= ?")
			args = append(args, t.UTC())
		}
	}
	if scope.EndTime != "" {
		if t, err := time.Parse(time.RFC3339Nano, scope.EndTime); err == nil {
			where = append(where, "event_time < ?")
			args = append(args, t.UTC())
		}
	}
	if scope.MatchedHostsActive {
		if len(scope.MatchedHosts) == 0 {
			return nil, nil, true
		}
		where = append(where, "lower(target_host) IN (?)")
		args = append(args, scope.MatchedHosts)
	}
	return where, args, false
}

func matchingIDsByToken(idToName map[string]string, token string) []string {
	if len(idToName) == 0 {
		return nil
	}
	var matched []string
	for id, name := range idToName {
		if strings.Contains(strings.ToLower(name), token) {
			matched = append(matched, id)
		}
	}
	return matched
}

func (c *ClickHouseEventStore) ListLogEventsPage(
	ctx context.Context,
	params logEventsPageParams,
	nodeNames, userNames map[string]string,
) (int64, []LogEventDetail, error) {
	where, args, impossible := buildClickHousePredicates(params.logEventScope, nodeNames, userNames)
	if impossible {
		return 0, []LogEventDetail{}, nil
	}
	whereSQL := strings.Join(where, " AND ")

	var total uint64
	if err := c.conn.QueryRow(ctx, "SELECT count() FROM connection_events WHERE "+whereSQL, args...).Scan(&total); err != nil {
		return 0, nil, err
	}
	if total == 0 {
		return 0, []LogEventDetail{}, nil
	}

	listArgs := append(append([]any{}, args...), params.Limit, params.Offset)
	query := `
SELECT
  id, event_time, node_id, node_name, proxy_user_id, user_name, auth_name,
  source_ip, target_host, target_port, domain, network, ip_version, protocol,
  inbound, inbound_type, rule, outbound, outbound_type, chain, connection_id,
  connections_opened, connections_closed, uplink_bytes, downlink_bytes,
  duration_ms_total, window_start, window_end, created_at
FROM connection_events
WHERE ` + whereSQL + `
ORDER BY event_time DESC, id DESC
LIMIT ? OFFSET ?`

	rows, err := c.conn.Query(ctx, query, listArgs...)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]LogEventDetail, 0, min(params.Limit, 50))
	for rows.Next() {
		var (
			id, nodeID, nodeName, proxyUserID, userName, authName string
			sourceIP, targetHost, domain, network, protocol       string
			inbound, inboundType, rule, outbound, outboundType    string
			chain, connectionID                                   string
			eventTime, windowStart, windowEnd, createdAt          time.Time
			targetPort                                            uint16
			ipVersion                                             uint8
			opened, closed                                        uint32
			up, down, dur                                         uint64
		)
		if err := rows.Scan(
			&id, &eventTime, &nodeID, &nodeName, &proxyUserID, &userName, &authName,
			&sourceIP, &targetHost, &targetPort, &domain, &network, &ipVersion, &protocol,
			&inbound, &inboundType, &rule, &outbound, &outboundType, &chain, &connectionID,
			&opened, &closed, &up, &down, &dur, &windowStart, &windowEnd, &createdAt,
		); err != nil {
			return 0, nil, err
		}
		if name, ok := nodeNames[nodeID]; ok {
			nodeName = name
		}
		if proxyUserID != "" {
			if name, ok := userNames[proxyUserID]; ok {
				userName = name
			}
		}
		eventTimeStr := eventTime.UTC().Format(model.ConnectionInstantLayout)
		var startedAt *string
		if connectionID != "" {
			s := eventTimeStr
			startedAt = &s
		}
		ipVerVal := int64(ipVersion)
		upVal := int64(up)
		downVal := int64(down)
		durVal := int64(dur)
		closedVal := int64(closed)
		out = append(out, LogEventDetail{
			ID:                id,
			EventTime:         eventTimeStr,
			NodeID:            nodeID,
			NodeName:          nodeName,
			ProxyUserID:       sql.NullString{String: proxyUserID, Valid: proxyUserID != ""},
			UserName:          userName,
			AuthName:          authName,
			SourceIp:          sourceIP,
			TargetHost:        targetHost,
			TargetPort:        int64(targetPort),
			Action:            "connect",
			Count:             int64(opened),
			WindowStart:       windowStart.UTC().Format(model.ConnectionInstantLayout),
			WindowEnd:         windowEnd.UTC().Format(model.ConnectionInstantLayout),
			CreatedAt:         createdAt.UTC().Format(model.ConnectionInstantLayout),
			Source:            "stream",
			ConnectionID:      connectionID,
			StartedAt:         startedAt,
			Domain:            domain,
			Network:           network,
			IPVersion:         &ipVerVal,
			Protocol:          protocol,
			Inbound:           inbound,
			InboundType:       inboundType,
			Rule:              rule,
			Outbound:          outbound,
			OutboundType:      outboundType,
			Chain:             chain,
			UplinkBytes:       &upVal,
			DownlinkBytes:     &downVal,
			DurationMs:        &durVal,
			ConnectionsClosed: &closedVal,
		})
	}
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}
	return int64(total), out, nil
}

func clickHouseBucketExpr(bucket Bucket, offsetMinutes int) string {
	if bucket != BucketDay {
		return "formatDateTime(toStartOfHour(event_time, 'UTC'), '%Y-%m-%dT%H:00:00Z', 'UTC')"
	}
	// ClickHouse formatDateTime uses MySQL specifiers: %i is minutes (%M is month name).
	return fmt.Sprintf(
		"formatDateTime(toDateTime(toStartOfDay(event_time + toIntervalMinute(%d), 'UTC'), 'UTC') - toIntervalMinute(%d), '%%Y-%%m-%%dT%%H:%%i:%%SZ', 'UTC')",
		offsetMinutes,
		offsetMinutes,
	)
}

func (c *ClickHouseEventStore) NetworkEventSeries(
	ctx context.Context,
	scope logEventScope,
	group NetworkEventSeriesGroup,
	bucket Bucket,
	offsetMinutes int,
	start, end time.Time,
	limit int64,
	nodeNames, userNames map[string]string,
) (NetworkEventSeriesResult, error) {
	where, args, impossible := buildClickHousePredicates(scope, nodeNames, userNames)
	if impossible {
		if group == NetworkEventSeriesGroupTotal {
			return NetworkEventSeriesResult{
				Series: []NetworkEventSeries{{
					Key:    networkEventSeriesTotalKey,
					Label:  networkEventSeriesTotalLabel,
					Points: zeroFillNetworkEventPoints(start, end, bucket, offsetMinutes, nil),
				}},
				Actions: []ActionCount{},
			}, nil
		}
		return NetworkEventSeriesResult{Series: []NetworkEventSeries{}, Actions: []ActionCount{}}, nil
	}
	whereSQL := strings.Join(where, " AND ")

	var totalCount uint64
	if err := c.conn.QueryRow(ctx, "SELECT sum(toUInt64(connections_opened)) FROM connection_events WHERE "+whereSQL, args...).Scan(&totalCount); err != nil {
		return NetworkEventSeriesResult{}, err
	}
	actions := []ActionCount{}
	if totalCount > 0 {
		actions = append(actions, ActionCount{Action: "connect", Count: int64(totalCount)})
	}

	bExpr := clickHouseBucketExpr(bucket, offsetMinutes)

	if group == NetworkEventSeriesGroupTotal {
		rows, err := c.conn.Query(ctx,
			"SELECT "+bExpr+" AS bucket_key, sum(toUInt64(connections_opened)) AS connections FROM connection_events WHERE "+whereSQL+" GROUP BY bucket_key",
			args...,
		)
		if err != nil {
			return NetworkEventSeriesResult{}, err
		}
		defer func() { _ = rows.Close() }()
		present := make(map[string]NetworkEventPoint)
		var total int64
		for rows.Next() {
			var bk string
			var cnt uint64
			if err := rows.Scan(&bk, &cnt); err != nil {
				return NetworkEventSeriesResult{}, err
			}
			bs, err := ParseBucketKey(bk)
			if err != nil {
				return NetworkEventSeriesResult{}, err
			}
			present[bk] = NetworkEventPoint{BucketStart: bs, Count: int64(cnt)}
			total += int64(cnt)
		}
		if err := rows.Err(); err != nil {
			return NetworkEventSeriesResult{}, err
		}
		return NetworkEventSeriesResult{
			Series: []NetworkEventSeries{{
				Key:    networkEventSeriesTotalKey,
				Label:  networkEventSeriesTotalLabel,
				Points: zeroFillNetworkEventPoints(start, end, bucket, offsetMinutes, present),
				Total:  total,
			}},
			Actions: actions,
		}, nil
	}

	var keyCol string
	switch group {
	case NetworkEventSeriesGroupAction:
		keyCol = "'connect'"
	case NetworkEventSeriesGroupNode:
		keyCol = "node_id"
	case NetworkEventSeriesGroupUser:
		keyCol = "proxy_user_id"
	default:
		return NetworkEventSeriesResult{}, fmt.Errorf("unsupported network event series group %q", group)
	}

	topArgs := append(append([]any{}, args...), limit+1)
	topRows, err := c.conn.Query(ctx,
		"SELECT "+keyCol+" AS series_key, sum(toUInt64(connections_opened)) AS connections FROM connection_events WHERE "+whereSQL+" GROUP BY series_key ORDER BY connections DESC, series_key ASC LIMIT ?",
		topArgs...,
	)
	if err != nil {
		return NetworkEventSeriesResult{}, err
	}
	defer func() { _ = topRows.Close() }()

	rawKeys := make([]string, 0, limit+1)
	totals := make(map[string]int64, limit+1)
	for topRows.Next() {
		var k string
		var cnt uint64
		if err := topRows.Scan(&k, &cnt); err != nil {
			return NetworkEventSeriesResult{}, err
		}
		rawKeys = append(rawKeys, k)
		totals[k] = int64(cnt)
	}
	if err := topRows.Err(); err != nil {
		return NetworkEventSeriesResult{}, err
	}
	truncated := int64(len(rawKeys)) > limit
	if truncated {
		rawKeys = rawKeys[:limit]
	}
	if len(rawKeys) == 0 {
		return NetworkEventSeriesResult{Series: []NetworkEventSeries{}, Actions: actions}, nil
	}

	seriesArgs := append(append([]any{}, args...), rawKeys)
	sRows, err := c.conn.Query(ctx,
		"SELECT "+keyCol+" AS series_key, "+bExpr+" AS bucket_key, sum(toUInt64(connections_opened)) AS connections FROM connection_events WHERE "+whereSQL+" AND "+keyCol+" IN (?) GROUP BY series_key, bucket_key",
		seriesArgs...,
	)
	if err != nil {
		return NetworkEventSeriesResult{}, err
	}
	defer func() { _ = sRows.Close() }()

	present := make(map[string]map[string]NetworkEventPoint, len(rawKeys))
	for sRows.Next() {
		var k, bk string
		var cnt uint64
		if err := sRows.Scan(&k, &bk, &cnt); err != nil {
			return NetworkEventSeriesResult{}, err
		}
		bs, err := ParseBucketKey(bk)
		if err != nil {
			return NetworkEventSeriesResult{}, err
		}
		m, ok := present[k]
		if !ok {
			m = make(map[string]NetworkEventPoint)
			present[k] = m
		}
		m[bk] = NetworkEventPoint{BucketStart: bs, Count: int64(cnt)}
	}
	if err := sRows.Err(); err != nil {
		return NetworkEventSeriesResult{}, err
	}

	series := make([]NetworkEventSeries, 0, len(rawKeys))
	for _, rawKey := range rawKeys {
		label := rawKey
		switch group {
		case NetworkEventSeriesGroupNode:
			if name, ok := nodeNames[rawKey]; ok {
				label = name
			}
		case NetworkEventSeriesGroupUser:
			if rawKey == "" {
				label = "Unattributed"
			} else if name, ok := userNames[rawKey]; ok {
				label = name
			}
		}
		series = append(series, NetworkEventSeries{
			Key:    label,
			Label:  label,
			Points: zeroFillNetworkEventPoints(start, end, bucket, offsetMinutes, present[rawKey]),
			Total:  totals[rawKey],
		})
	}
	return NetworkEventSeriesResult{Series: series, Actions: actions, Truncated: truncated}, nil
}

func (c *ClickHouseEventStore) NetworkEventHostCounts(
	ctx context.Context,
	scope logEventScope,
	limit int64,
	nodeNames, userNames map[string]string,
) ([]HostCount, bool, error) {
	where, args, impossible := buildClickHousePredicates(scope, nodeNames, userNames)
	if impossible {
		return []HostCount{}, false, nil
	}
	if limit <= 0 || limit > networkEventHostScanCap {
		limit = networkEventHostScanCap
	}
	whereSQL := strings.Join(where, " AND ")
	queryArgs := append(append([]any{}, args...), limit+1)
	query := `
SELECT target_host_lower AS host, sum(toUInt64(connections_opened)) AS connections, max(window_end) AS last_seen
FROM connection_events
WHERE ` + whereSQL + `
GROUP BY host
ORDER BY connections DESC, host ASC
LIMIT ?`

	rows, err := c.conn.Query(ctx, query, queryArgs...)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()

	hosts := make([]HostCount, 0, 128)
	for rows.Next() {
		var host string
		var cnt uint64
		var lastSeen time.Time
		if err := rows.Scan(&host, &cnt, &lastSeen); err != nil {
			return nil, false, err
		}
		hosts = append(hosts, HostCount{
			Host:        host,
			Connections: int64(cnt),
			LastSeen:    lastSeen.UTC().Format(model.ConnectionInstantLayout),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	truncated := int64(len(hosts)) > limit
	if truncated {
		hosts = hosts[:limit]
	}
	return hosts, truncated, nil
}

func (c *ClickHouseEventStore) InsertTrafficMinutes(ctx context.Context, rows []TrafficMinuteRow) error {
	if len(rows) == 0 {
		return nil
	}
	batch, err := c.conn.PrepareBatch(ctx, `INSERT INTO traffic_usage_minutely (
		bucket_minute, node_id, proxy_user_id, proxy_id,
		uplink_raw_bytes, uplink_billable_bytes, downlink_raw_bytes, downlink_billable_bytes
	)`)
	if err != nil {
		return fmt.Errorf("prepare clickhouse traffic batch: %w", err)
	}
	for _, r := range rows {
		if err := batch.Append(
			r.BucketMinute.UTC().Truncate(time.Minute),
			r.NodeID,
			r.ProxyUserID,
			r.ProxyID,
			uint64(max(0, r.UplinkRawBytes)),
			uint64(max(0, r.UplinkBillableBytes)),
			uint64(max(0, r.DownlinkRawBytes)),
			uint64(max(0, r.DownlinkBillableBytes)),
		); err != nil {
			return fmt.Errorf("append clickhouse traffic row: %w", err)
		}
	}
	return batch.Send()
}

func clickHouseTrafficBucketExpr(bucket Bucket, offsetMinutes int) string {
	switch bucket {
	case BucketMinute:
		return "formatDateTime(toStartOfMinute(bucket_minute, 'UTC'), '%Y-%m-%dT%H:%i:00Z', 'UTC')"
	case BucketFiveMin:
		return "formatDateTime(toStartOfFiveMinutes(bucket_minute, 'UTC'), '%Y-%m-%dT%H:%i:00Z', 'UTC')"
	case BucketHour:
		return "formatDateTime(toStartOfHour(bucket_minute, 'UTC'), '%Y-%m-%dT%H:00:00Z', 'UTC')"
	default:
		return fmt.Sprintf(
			"formatDateTime(toDateTime(toStartOfDay(bucket_minute + toIntervalMinute(%d), 'UTC'), 'UTC') - toIntervalMinute(%d), '%%Y-%%m-%%dT%%H:%%i:%%SZ', 'UTC')",
			offsetMinutes,
			offsetMinutes,
		)
	}
}

func (c *ClickHouseEventStore) TrafficSeries(
	ctx context.Context,
	filter TrafficSeriesFilter,
	scope trafficSeriesScope,
	deletedUserIDs []string,
	nodeNames, userNames map[string]string,
) (TrafficSeriesResult, error) {
	group := filter.Group
	if group == "" {
		group = TrafficSeriesGroupTotal
	}
	bucket := filter.Bucket
	if bucket == "" {
		bucket = BucketHour
	}

	where := []string{
		"bucket_minute >= ?",
		"bucket_minute <= ?",
	}
	args := []any{
		filter.Start.UTC().Truncate(time.Minute),
		filter.End.UTC().Truncate(time.Minute),
	}
	if len(deletedUserIDs) > 0 {
		where = append(where, "proxy_user_id NOT IN (?)")
		args = append(args, deletedUserIDs)
	}
	if scope.NodeID != "" {
		where = append(where, "node_id = ?")
		args = append(args, scope.NodeID)
	}
	if scope.UserID != "" {
		where = append(where, "proxy_user_id = ?")
		args = append(args, scope.UserID)
	}
	whereSQL := strings.Join(where, " AND ")
	bExpr := clickHouseTrafficBucketExpr(bucket, filter.OffsetMinutes)

	if group == TrafficSeriesGroupTotal {
		rows, err := c.conn.Query(ctx, `
SELECT
  `+bExpr+` AS bucket_key,
  sum(uplink_raw_bytes),
  sum(uplink_billable_bytes),
  sum(downlink_raw_bytes),
  sum(downlink_billable_bytes)
FROM traffic_usage_minutely
WHERE `+whereSQL+`
GROUP BY bucket_key`, args...)
		if err != nil {
			return TrafficSeriesResult{}, err
		}
		defer func() { _ = rows.Close() }()
		present := make(map[string]TrafficPoint)
		for rows.Next() {
			var bk string
			var uRaw, uBill, dRaw, dBill uint64
			if err := rows.Scan(&bk, &uRaw, &uBill, &dRaw, &dBill); err != nil {
				return TrafficSeriesResult{}, err
			}
			bs, err := ParseBucketKey(bk)
			if err != nil {
				continue
			}
			present[bk] = TrafficPoint{
				BucketStart:           bs,
				UplinkRawBytes:        int64(uRaw),
				UplinkBillableBytes:   int64(uBill),
				DownlinkRawBytes:      int64(dRaw),
				DownlinkBillableBytes: int64(dBill),
			}
		}
		if err := rows.Err(); err != nil {
			return TrafficSeriesResult{}, err
		}
		series := trafficSeriesFromBuckets(trafficSeriesTotalKey, trafficSeriesTotalLabel, present, filter, bucket)
		return TrafficSeriesResult{Series: []TrafficSeries{series}}, nil
	}

	var keyCol string
	var nameMap map[string]string
	switch group {
	case TrafficSeriesGroupUser:
		keyCol = "proxy_user_id"
		nameMap = userNames
	case TrafficSeriesGroupNode:
		keyCol = "node_id"
		nameMap = nodeNames
	default:
		return TrafficSeriesResult{}, fmt.Errorf("group must be total, user or node")
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = trafficSeriesDefaultLimit
	}
	if limit > trafficSeriesMaxLimit {
		limit = trafficSeriesMaxLimit
	}

	topArgs := append(append([]any{}, args...), limit+1)
	topRows, err := c.conn.Query(ctx, `
SELECT
  `+keyCol+` AS series_key,
  sum(uplink_billable_bytes + downlink_billable_bytes) AS billable_bytes
FROM traffic_usage_minutely
WHERE `+whereSQL+`
GROUP BY series_key
ORDER BY billable_bytes DESC, series_key ASC
LIMIT ?`, topArgs...)
	if err != nil {
		return TrafficSeriesResult{}, err
	}
	defer func() { _ = topRows.Close() }()

	rankedIDs := make([]string, 0, limit+1)
	for topRows.Next() {
		var id string
		var bill uint64
		if err := topRows.Scan(&id, &bill); err != nil {
			return TrafficSeriesResult{}, err
		}
		rankedIDs = append(rankedIDs, id)
	}
	if err := topRows.Err(); err != nil {
		return TrafficSeriesResult{}, err
	}
	truncated := int64(len(rankedIDs)) > limit
	if truncated {
		rankedIDs = rankedIDs[:limit]
	}
	if len(rankedIDs) == 0 {
		return TrafficSeriesResult{Series: []TrafficSeries{}}, nil
	}

	bucketArgs := append(append([]any{}, args...), rankedIDs)
	bRows, err := c.conn.Query(ctx, `
SELECT
  `+keyCol+` AS series_key,
  `+bExpr+` AS bucket_key,
  sum(uplink_raw_bytes),
  sum(uplink_billable_bytes),
  sum(downlink_raw_bytes),
  sum(downlink_billable_bytes)
FROM traffic_usage_minutely
WHERE `+whereSQL+` AND `+keyCol+` IN (?)
GROUP BY series_key, bucket_key`, bucketArgs...)
	if err != nil {
		return TrafficSeriesResult{}, err
	}
	defer func() { _ = bRows.Close() }()

	buckets := make(map[string]map[string]TrafficPoint, len(rankedIDs))
	for bRows.Next() {
		var sk, bk string
		var uRaw, uBill, dRaw, dBill uint64
		if err := bRows.Scan(&sk, &bk, &uRaw, &uBill, &dRaw, &dBill); err != nil {
			return TrafficSeriesResult{}, err
		}
		bs, err := ParseBucketKey(bk)
		if err != nil {
			continue
		}
		m, ok := buckets[sk]
		if !ok {
			m = make(map[string]TrafficPoint)
			buckets[sk] = m
		}
		m[bk] = TrafficPoint{
			BucketStart:           bs,
			UplinkRawBytes:        int64(uRaw),
			UplinkBillableBytes:   int64(uBill),
			DownlinkRawBytes:      int64(dRaw),
			DownlinkBillableBytes: int64(dBill),
		}
	}
	if err := bRows.Err(); err != nil {
		return TrafficSeriesResult{}, err
	}

	series := make([]TrafficSeries, 0, len(rankedIDs))
	for _, id := range rankedIDs {
		label := id
		if name, ok := nameMap[id]; ok && name != "" {
			label = name
		}
		series = append(series, trafficSeriesFromBuckets(label, label, buckets[id], filter, bucket))
	}
	return TrafficSeriesResult{Series: series, Truncated: truncated}, nil
}

func (c *ClickHouseEventStore) InsertNodeNetworkTrafficMinutes(ctx context.Context, rows []NodeNetworkTrafficMinuteRow) error {
	if len(rows) == 0 {
		return nil
	}
	batch, err := c.conn.PrepareBatch(ctx, `INSERT INTO node_network_traffic_minutely (
		bucket_minute, node_id, rx_bytes, tx_bytes
	)`)
	if err != nil {
		return fmt.Errorf("prepare clickhouse node network traffic batch: %w", err)
	}
	for _, r := range rows {
		if err := batch.Append(
			r.BucketMinute.UTC().Truncate(time.Minute),
			r.NodeID,
			uint64(max(0, r.RxBytes)),
			uint64(max(0, r.TxBytes)),
		); err != nil {
			return fmt.Errorf("append clickhouse node network traffic row: %w", err)
		}
	}
	return batch.Send()
}

func (c *ClickHouseEventStore) SumNodeNICTraffic(ctx context.Context, windows map[string]NodeTrafficWindow) (map[string]NodeNICRangeSummary, error) {
	out := make(map[string]NodeNICRangeSummary, len(windows))
	if len(windows) == 0 {
		return out, nil
	}
	clauses := make([]string, 0, len(windows))
	args := make([]any, 0, len(windows)*3)
	for nodeID, w := range windows {
		startMin := w.Start.UTC().Truncate(time.Minute)
		endMin := w.End.UTC().Truncate(time.Minute)
		if !startMin.Before(endMin) {
			continue
		}
		clauses = append(clauses, "(node_id = ? AND bucket_minute >= ? AND bucket_minute < ?)")
		args = append(args, nodeID, startMin, endMin)
	}
	if len(clauses) == 0 {
		return out, nil
	}
	rows, err := c.conn.Query(ctx, `
SELECT
  node_id,
  sum(rx_bytes),
  sum(tx_bytes),
  min(bucket_minute)
FROM node_network_traffic_minutely
WHERE `+strings.Join(clauses, " OR ")+`
GROUP BY node_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			nodeID   string
			rx, tx   uint64
			firstMin time.Time
		)
		if err := rows.Scan(&nodeID, &rx, &tx, &firstMin); err != nil {
			return nil, err
		}
		out[nodeID] = NodeNICRangeSummary{
			RxBytes:     int64(rx),
			TxBytes:     int64(tx),
			FirstMinute: firstMin.UTC(),
			HasData:     !firstMin.IsZero(),
		}
	}
	return out, rows.Err()
}

func (c *ClickHouseEventStore) SumNodeSingBoxTraffic(ctx context.Context, windows map[string]NodeTrafficWindow) (map[string]NodeSingBoxRangeSummary, error) {
	out := make(map[string]NodeSingBoxRangeSummary, len(windows))
	if len(windows) == 0 {
		return out, nil
	}
	clauses := make([]string, 0, len(windows))
	args := make([]any, 0, len(windows)*3)
	for nodeID, w := range windows {
		startMin := w.Start.UTC().Truncate(time.Minute)
		endMin := w.End.UTC().Truncate(time.Minute)
		if !startMin.Before(endMin) {
			continue
		}
		clauses = append(clauses, "(node_id = ? AND bucket_minute >= ? AND bucket_minute < ?)")
		args = append(args, nodeID, startMin, endMin)
	}
	if len(clauses) == 0 {
		return out, nil
	}
	rows, err := c.conn.Query(ctx, `
SELECT
  node_id,
  sum(uplink_raw_bytes),
  sum(downlink_raw_bytes)
FROM traffic_usage_minutely
WHERE `+strings.Join(clauses, " OR ")+`
GROUP BY node_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			nodeID   string
			up, down uint64
		)
		if err := rows.Scan(&nodeID, &up, &down); err != nil {
			return nil, err
		}
		out[nodeID] = NodeSingBoxRangeSummary{
			UplinkRawBytes:   int64(up),
			DownlinkRawBytes: int64(down),
		}
	}
	return out, rows.Err()
}

func (c *ClickHouseEventStore) InsertNodeSystemMetrics(ctx context.Context, nodeID string, observedAt time.Time, report SystemMetricsReport) error {
	return c.conn.Exec(ctx, `INSERT INTO node_system_metrics (
		observed_at, node_id, cpu_percent, mem_used_bytes, mem_total_bytes, swap_used_bytes,
		disk_used_bytes, disk_total_bytes, load1, net_rx_bytes_per_sec, net_tx_bytes_per_sec,
		tcp_connections, udp_connections, sing_box_rss_bytes, sing_box_fds
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		observedAt.UTC(),
		nodeID,
		float32(report.CPUPercent),
		report.MemUsedBytes,
		report.MemTotalBytes,
		report.SwapUsedBytes,
		report.DiskUsedBytes,
		report.DiskTotalBytes,
		float32(report.Load1),
		report.NetRxBytesPerSec,
		report.NetTxBytesPerSec,
		uint32(max(0, report.TCPConnections)),
		uint32(max(0, report.UDPConnections)),
		report.SingBoxRSSBytes,
		uint32(max(0, report.SingBoxFDs)),
	)
}

func (c *ClickHouseEventStore) NodeSystemMetricsSeries(ctx context.Context, nodeID string, start, end time.Time, bucketSeconds int64) ([]NodeMetricsPoint, error) {
	if bucketSeconds <= 0 {
		bucketSeconds = 60
	}
	query := fmt.Sprintf(`
SELECT
  toStartOfInterval(observed_at, INTERVAL %d SECOND, 'UTC') AS bucket_start,
  avg(cpu_percent),
  toUInt64(round(avg(mem_used_bytes))),
  toUInt64(round(avg(mem_total_bytes))),
  toUInt64(round(avg(disk_used_bytes))),
  toUInt64(round(avg(disk_total_bytes))),
  avg(load1),
  avg(net_rx_bytes_per_sec),
  avg(net_tx_bytes_per_sec),
  toInt32(round(avg(tcp_connections))),
  toInt32(round(avg(udp_connections))),
  toUInt64(round(avg(sing_box_rss_bytes))),
  toInt32(round(avg(sing_box_fds)))
FROM node_system_metrics
WHERE node_id = ? AND observed_at >= ? AND observed_at <= ?
GROUP BY bucket_start
ORDER BY bucket_start ASC`, bucketSeconds)
	rows, err := c.conn.Query(ctx, query, nodeID, start.UTC(), end.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]NodeMetricsPoint, 0, 128)
	for rows.Next() {
		var (
			p        NodeMetricsPoint
			tcp, udp int32
			fds      int32
		)
		if err := rows.Scan(
			&p.BucketStart,
			&p.CPUPercent,
			&p.MemUsedBytes,
			&p.MemTotalBytes,
			&p.DiskUsedBytes,
			&p.DiskTotalBytes,
			&p.Load1,
			&p.NetRxBytesPerSec,
			&p.NetTxBytesPerSec,
			&tcp,
			&udp,
			&p.SingBoxRSSBytes,
			&fds,
		); err != nil {
			return nil, err
		}
		p.BucketStart = p.BucketStart.UTC()
		p.TCPConnections = int(tcp)
		p.UDPConnections = int(udp)
		p.SingBoxFDs = int(fds)
		out = append(out, p)
	}
	return out, rows.Err()
}
