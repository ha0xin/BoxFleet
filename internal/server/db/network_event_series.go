package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// NetworkEventSeriesGroup is the dimension a bucketed event series splits on.
// There is deliberately no proxy grouping: log_events carries no proxy_id, so
// only traffic can be attributed to a proxy.
type NetworkEventSeriesGroup string

const (
	NetworkEventSeriesGroupTotal  NetworkEventSeriesGroup = "total"
	NetworkEventSeriesGroupAction NetworkEventSeriesGroup = "action"
	NetworkEventSeriesGroupNode   NetworkEventSeriesGroup = "node"
	NetworkEventSeriesGroupUser   NetworkEventSeriesGroup = "user"
)

const (
	networkEventSeriesDefaultLimit = 25
	networkEventSeriesMaxLimit     = 100
	networkEventSeriesTotalKey     = "total"
	networkEventSeriesTotalLabel   = "All events"
)

// NetworkEventSeriesFilter scopes a bucketed count series. The embedded
// LogEventFilter is the same shape the paged table uses, so the chart and the
// rows beneath it can never disagree about what is being counted.
type NetworkEventSeriesFilter struct {
	LogEventFilter
	Bucket        Bucket
	OffsetMinutes int
	Group         NetworkEventSeriesGroup
	Limit         int64
}

// NetworkEventPoint is one bucket. Counts are connections, never bytes:
// log_events has no byte columns and traffic_usage_deltas has no host column,
// so bytes cannot be attributed to a destination at all.
type NetworkEventPoint struct {
	BucketStart time.Time `json:"bucket_start"`
	Count       int64     `json:"count"`
}

type NetworkEventSeries struct {
	Key    string              `json:"key"`
	Label  string              `json:"label"`
	Points []NetworkEventPoint `json:"points"`
	Total  int64               `json:"total"`
}

// ActionCount is one row of the unbucketed action histogram. In practice this
// is a single "connect" row: parseSingBoxLogEvent also emits invalid_connection
// and outbound_connect, but neither carries an auth name, so RecordLogEvents
// drops both before they reach the table.
type ActionCount struct {
	Action string `db:"action" json:"action"`
	Count  int64  `db:"connections" json:"count"`
}

type NetworkEventSeriesResult struct {
	Series    []NetworkEventSeries
	Actions   []ActionCount
	Truncated bool
}

// NetworkEventSeries buckets connection counts over the filtered window. The
// server owns bucketing and zero-fill end to end, so every bucket in the
// window is present in the result whether or not it had rows.
//
// Unlike the traffic series, this read does not exclude soft-deleted users: the
// paged event table joins proxy_users without a deleted_at filter, and a chart
// that counts fewer events than the rows below it reads as a data bug. The
// asymmetry is intentional — each aggregation matches the pipeline it extends.
func (db *DB) NetworkEventSeries(ctx context.Context, filter NetworkEventSeriesFilter) (NetworkEventSeriesResult, error) {
	group := filter.Group
	if group == "" {
		group = NetworkEventSeriesGroupTotal
	}
	bucket := filter.Bucket
	if bucket == "" {
		bucket = BucketHour
	}
	if err := ValidateBucketOffsetMinutes(filter.OffsetMinutes); err != nil {
		return NetworkEventSeriesResult{}, err
	}
	scope, err := db.resolveLogEventScope(ctx, filter.LogEventFilter)
	if err != nil {
		return NetworkEventSeriesResult{}, err
	}
	start, end, err := parseLogEventWindow(scope)
	if err != nil {
		return NetworkEventSeriesResult{}, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = networkEventSeriesDefaultLimit
	}
	if limit > networkEventSeriesMaxLimit {
		limit = networkEventSeriesMaxLimit
	}
	if db.eventStore != nil {
		nodeNames, userNames, err := db.loadIdentityMaps(ctx)
		if err != nil {
			return NetworkEventSeriesResult{}, err
		}
		return db.eventStore.NetworkEventSeries(ctx, scope, group, bucket, filter.OffsetMinutes, start, end, limit, nodeNames, userNames)
	}

	actions, err := db.networkEventActionCounts(ctx, scope)
	if err != nil {
		return NetworkEventSeriesResult{}, err
	}
	if group == NetworkEventSeriesGroupTotal {
		series, err := db.networkEventTotalSeries(ctx, scope, bucket, filter.OffsetMinutes, start, end)
		if err != nil {
			return NetworkEventSeriesResult{}, err
		}
		return NetworkEventSeriesResult{Series: []NetworkEventSeries{series}, Actions: actions}, nil
	}
	series, truncated, err := db.networkEventGroupedSeries(ctx, scope, group, bucket, filter.OffsetMinutes, start, end, limit)
	if err != nil {
		return NetworkEventSeriesResult{}, err
	}
	return NetworkEventSeriesResult{Series: series, Actions: actions, Truncated: truncated}, nil
}

// parseLogEventWindow reads the scope's window back out as instants. A series
// without both ends cannot be zero-filled, so an open window is an error here
// rather than a silently ragged chart.
func parseLogEventWindow(scope logEventScope) (time.Time, time.Time, error) {
	if scope.StartTime == "" || scope.EndTime == "" {
		return time.Time{}, time.Time{}, errors.New("start and end are required for a bucketed series")
	}
	start, err := time.Parse(time.RFC3339Nano, scope.StartTime)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("start must be RFC3339 time: %w", err)
	}
	end, err := time.Parse(time.RFC3339Nano, scope.EndTime)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("end must be RFC3339 time: %w", err)
	}
	if end.Before(start) {
		return time.Time{}, time.Time{}, errors.New("end must not be before start")
	}
	return start.UTC(), end.UTC(), nil
}

func (db *DB) networkEventTotalSeries(
	ctx context.Context,
	scope logEventScope,
	bucket Bucket,
	offsetMinutes int,
	start, end time.Time,
) (NetworkEventSeries, error) {
	searchJoin, where, args := buildLogEventPredicates(scope)
	// Table, counts and buckets all use the stable connection start time.
	query := `
SELECT ` + bucketExpr("e.event_time", bucket, offsetMinutes) + ` AS bucket_key, SUM(e.count) AS connections
FROM network_event_records e` + searchJoin + `
WHERE ` + strings.Join(where, " AND ") + `
GROUP BY bucket_key`
	var scanned []struct {
		BucketKey   string `db:"bucket_key"`
		Connections int64  `db:"connections"`
	}
	if err := db.sqlx.SelectContext(ctx, &scanned, query, args...); err != nil {
		return NetworkEventSeries{}, err
	}
	present := make(map[string]NetworkEventPoint, len(scanned))
	var total int64
	for _, row := range scanned {
		bucketStart, err := ParseBucketKey(row.BucketKey)
		if err != nil {
			return NetworkEventSeries{}, err
		}
		present[row.BucketKey] = NetworkEventPoint{BucketStart: bucketStart, Count: row.Connections}
		total += row.Connections
	}
	return NetworkEventSeries{
		Key:    networkEventSeriesTotalKey,
		Label:  networkEventSeriesTotalLabel,
		Points: zeroFillNetworkEventPoints(start, end, bucket, offsetMinutes, present),
		Total:  total,
	}, nil
}

func (db *DB) networkEventGroupedSeries(
	ctx context.Context,
	scope logEventScope,
	group NetworkEventSeriesGroup,
	bucket Bucket,
	offsetMinutes int,
	start, end time.Time,
	limit int64,
) ([]NetworkEventSeries, bool, error) {
	keyExpr, groupJoin, err := networkEventSeriesKeyExpr(group)
	if err != nil {
		return nil, false, err
	}
	searchJoin, where, args := buildLogEventPredicates(scope)
	whereSQL := strings.Join(where, " AND ")
	from := `
FROM network_event_records e` + searchJoin + groupJoin

	// Rank the series first so the bucket scan is bounded by the keys that will
	// actually be rendered, rather than by however many users a scope covers.
	topQuery := `
SELECT ` + keyExpr + ` AS series_key, SUM(e.count) AS connections` + from + `
WHERE ` + whereSQL + `
GROUP BY series_key
ORDER BY connections DESC, series_key ASC
LIMIT ?`
	topArgs := append(append([]any{}, args...), limit+1)
	var topScanned []struct {
		SeriesKey   string `db:"series_key"`
		Connections int64  `db:"connections"`
	}
	if err := db.sqlx.SelectContext(ctx, &topScanned, topQuery, topArgs...); err != nil {
		return nil, false, err
	}
	keys := make([]string, 0, len(topScanned))
	totals := make(map[string]int64, len(topScanned))
	for _, row := range topScanned {
		keys = append(keys, row.SeriesKey)
		totals[row.SeriesKey] = row.Connections
	}
	truncated := int64(len(keys)) > limit
	if truncated {
		keys = keys[:limit]
	}
	if len(keys) == 0 {
		return []NetworkEventSeries{}, false, nil
	}

	seriesArgs := append(append([]any{}, args...), logEventKeyArgs(keys)...)
	seriesQuery := `
SELECT ` + keyExpr + ` AS series_key, ` + bucketExpr("e.event_time", bucket, offsetMinutes) + ` AS bucket_key, SUM(e.count) AS connections` + from + `
WHERE ` + whereSQL + ` AND ` + keyExpr + ` IN (` + logEventKeyPlaceholders(len(keys)) + `)
GROUP BY series_key, bucket_key`
	var seriesScanned []struct {
		SeriesKey   string `db:"series_key"`
		BucketKey   string `db:"bucket_key"`
		Connections int64  `db:"connections"`
	}
	if err := db.sqlx.SelectContext(ctx, &seriesScanned, seriesQuery, seriesArgs...); err != nil {
		return nil, false, err
	}
	present := make(map[string]map[string]NetworkEventPoint, len(keys))
	for _, row := range seriesScanned {
		bucketStart, err := ParseBucketKey(row.BucketKey)
		if err != nil {
			return nil, false, err
		}
		buckets, ok := present[row.SeriesKey]
		if !ok {
			buckets = make(map[string]NetworkEventPoint)
			present[row.SeriesKey] = buckets
		}
		buckets[row.BucketKey] = NetworkEventPoint{BucketStart: bucketStart, Count: row.Connections}
	}

	series := make([]NetworkEventSeries, 0, len(keys))
	for _, key := range keys {
		series = append(series, NetworkEventSeries{
			Key:    key,
			Label:  key,
			Points: zeroFillNetworkEventPoints(start, end, bucket, offsetMinutes, present[key]),
			Total:  totals[key],
		})
	}
	return series, truncated, nil
}

// networkEventSeriesKeyExpr maps a grouping onto the column that both keys and
// labels the series. Names rather than IDs, so a series key is also a value the
// caller can hand straight back as a filter.
func networkEventSeriesKeyExpr(group NetworkEventSeriesGroup) (keyExpr string, join string, err error) {
	switch group {
	case NetworkEventSeriesGroupAction:
		return "e.action", "", nil
	case NetworkEventSeriesGroupNode:
		return "n.name", "\nJOIN nodes n ON n.id = e.node_id", nil
	case NetworkEventSeriesGroupUser:
		// No deleted_at filter, matching the paged event table.
		return "COALESCE(u.name, 'Unattributed')", "\nLEFT JOIN proxy_users u ON u.id = e.proxy_user_id", nil
	default:
		return "", "", fmt.Errorf("unsupported network event series group %q", group)
	}
}

func (db *DB) networkEventActionCounts(ctx context.Context, scope logEventScope) ([]ActionCount, error) {
	searchJoin, where, args := buildLogEventPredicates(scope)
	query := `
SELECT e.action, SUM(e.count) AS connections
FROM network_event_records e` + searchJoin + `
WHERE ` + strings.Join(where, " AND ") + `
GROUP BY e.action
ORDER BY connections DESC, e.action ASC`
	counts := make([]ActionCount, 0, 4)
	if err := db.sqlx.SelectContext(ctx, &counts, query, args...); err != nil {
		return nil, err
	}
	return counts, nil
}

func zeroFillNetworkEventPoints(
	start, end time.Time,
	bucket Bucket,
	offsetMinutes int,
	present map[string]NetworkEventPoint,
) []NetworkEventPoint {
	return ZeroFillSeries(start, end, bucket, offsetMinutes, present, func(bucketStart time.Time) NetworkEventPoint {
		return NetworkEventPoint{BucketStart: bucketStart}
	})
}

func logEventKeyPlaceholders(count int) string {
	if count <= 0 {
		return ""
	}
	return strings.TrimPrefix(strings.Repeat(", ?", count), ", ")
}

func logEventKeyArgs(values []string) []any {
	args := make([]any, 0, len(values))
	for _, value := range values {
		args = append(args, value)
	}
	return args
}
