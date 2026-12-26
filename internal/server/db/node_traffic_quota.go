package db

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
	"time"
)

const (
	TrafficBillingBidirectional = "bidirectional"
	TrafficBillingOutbound      = "outbound"
	TrafficBillingInbound       = "inbound"
	TrafficBillingMax           = "max"

	TrafficSourceAuto    = "auto"
	TrafficSourceNIC     = "nic"
	TrafficSourceSingBox = "sing_box"
)

// NodeTrafficQuota configures a node's monthly traffic allowance, second-precision
// reset anchor (RFC3339 with optional timezone offset), billing direction mode,
// and preferred telemetry source.
type NodeTrafficQuota struct {
	QuotaBytes    int64  `json:"quota_bytes"`
	ResetAt       string `json:"reset_at,omitempty"`
	BillingMode   string `json:"billing_mode"`
	TrafficSource string `json:"traffic_source"`
}

// NodeTrafficCycle is the server-computed traffic consumption for a node's
// current monthly billing cycle.
type NodeTrafficCycle struct {
	QuotaBytes      int64   `json:"quota_bytes"`
	ResetAt         string  `json:"reset_at,omitempty"`
	BillingMode     string  `json:"billing_mode"`
	TrafficSource   string  `json:"traffic_source"`
	EffectiveSource string  `json:"effective_source"`
	CycleStart      string  `json:"cycle_start"`
	CycleEnd        string  `json:"cycle_end"`
	UsedBytes       int64   `json:"used_bytes"`
	RxBytes         int64   `json:"rx_bytes"`
	TxBytes         int64   `json:"tx_bytes"`
	ProjectedBytes  int64   `json:"projected_bytes"`
	Percent         float64 `json:"percent"`
	ElapsedFraction float64 `json:"elapsed_fraction"`
}

// NodeNetworkTrafficMinuteRow is one minute-bucketed host NIC RX/TX contribution.
type NodeNetworkTrafficMinuteRow struct {
	BucketMinute time.Time
	NodeID       string
	RxBytes      int64
	TxBytes      int64
}

// NodeTrafficWindow defines a half-open [Start, End) UTC window for a node.
type NodeTrafficWindow struct {
	Start time.Time
	End   time.Time
}

// NodeNICRangeSummary is the summed host NIC bytes for a node within a window.
type NodeNICRangeSummary struct {
	RxBytes     int64
	TxBytes     int64
	FirstMinute time.Time
	HasData     bool
}

// NodeSingBoxRangeSummary is the summed raw sing-box proxy bytes for a node within a window.
type NodeSingBoxRangeSummary struct {
	UplinkRawBytes   int64
	DownlinkRawBytes int64
}

func defaultNodeTrafficQuota() NodeTrafficQuota {
	return NodeTrafficQuota{
		QuotaBytes:    0,
		ResetAt:       "",
		BillingMode:   TrafficBillingBidirectional,
		TrafficSource: TrafficSourceAuto,
	}
}

func normalizeNodeTrafficQuota(raw NodeTrafficQuota) (NodeTrafficQuota, error) {
	if raw.QuotaBytes < 0 {
		return NodeTrafficQuota{}, fmt.Errorf("quota_bytes %d must not be negative", raw.QuotaBytes)
	}
	mode := strings.ToLower(strings.TrimSpace(raw.BillingMode))
	if mode == "" {
		mode = TrafficBillingBidirectional
	}
	switch mode {
	case TrafficBillingBidirectional, TrafficBillingOutbound, TrafficBillingInbound, TrafficBillingMax:
	default:
		return NodeTrafficQuota{}, fmt.Errorf("unsupported billing_mode %q", raw.BillingMode)
	}
	source := strings.ToLower(strings.TrimSpace(raw.TrafficSource))
	if source == "" {
		source = TrafficSourceAuto
	}
	switch source {
	case TrafficSourceAuto, TrafficSourceNIC, TrafficSourceSingBox:
	default:
		return NodeTrafficQuota{}, fmt.Errorf("unsupported traffic_source %q", raw.TrafficSource)
	}
	resetAt := strings.TrimSpace(raw.ResetAt)
	if resetAt != "" {
		parsed, err := time.Parse(time.RFC3339Nano, resetAt)
		if err != nil {
			parsed, err = time.Parse(time.RFC3339, resetAt)
			if err != nil {
				return NodeTrafficQuota{}, fmt.Errorf("reset_at %q must be an RFC3339 timestamp", raw.ResetAt)
			}
		}
		// Preserve exact second precision and the supplied timezone offset.
		resetAt = parsed.Truncate(time.Second).Format(time.RFC3339)
	}
	return NodeTrafficQuota{
		QuotaBytes:    raw.QuotaBytes,
		ResetAt:       resetAt,
		BillingMode:   mode,
		TrafficSource: source,
	}, nil
}

func isDefaultNodeTrafficQuota(q NodeTrafficQuota) bool {
	return q.QuotaBytes == 0 &&
		q.ResetAt == "" &&
		(q.BillingMode == "" || q.BillingMode == TrafficBillingBidirectional) &&
		(q.TrafficSource == "" || q.TrafficSource == TrafficSourceAuto)
}

// computeMonthlyTrafficCycle returns the active [start, end) cycle in UTC
// containing now, rolling monthly on the anchor's day-of-month and HH:MM:SS in
// the anchor's offset (clamping 29/30/31 to the last day of shorter months).
func computeMonthlyTrafficCycle(resetAt string, now time.Time) (time.Time, time.Time) {
	nowUTC := now.UTC()
	loc := time.UTC
	anchorDay, hour, minute, second := 1, 0, 0, 0
	if strings.TrimSpace(resetAt) != "" {
		if parsed, err := time.Parse(time.RFC3339, resetAt); err == nil {
			loc = parsed.Location()
			anchorDay = parsed.Day()
			hour, minute, second = parsed.Clock()
		}
	}
	resetInMonth := func(year int, month time.Month) time.Time {
		first := time.Date(year, month, 1, 0, 0, 0, 0, loc)
		y, mo, _ := first.Date()
		lastDay := time.Date(y, mo+1, 0, 0, 0, 0, 0, loc).Day()
		day := min(anchorDay, lastDay)
		return time.Date(y, mo, day, hour, minute, second, 0, loc).UTC()
	}
	nowLocal := nowUTC.In(loc)
	thisReset := resetInMonth(nowLocal.Year(), nowLocal.Month())
	if !nowUTC.Before(thisReset) {
		return thisReset, resetInMonth(nowLocal.Year(), nowLocal.Month()+1)
	}
	return resetInMonth(nowLocal.Year(), nowLocal.Month()-1), thisReset
}

func billedTrafficBytes(mode string, rx, tx int64) int64 {
	switch mode {
	case TrafficBillingOutbound:
		return tx
	case TrafficBillingInbound:
		return rx
	case TrafficBillingMax:
		return max(rx, tx)
	default:
		return rx + tx
	}
}

func (db *DB) ListNodeTrafficQuotas(ctx context.Context) (map[string]NodeTrafficQuota, error) {
	rows, err := db.q.ListNodeTrafficQuotas(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]NodeTrafficQuota, len(rows))
	for _, row := range rows {
		out[row.NodeID] = NodeTrafficQuota{
			QuotaBytes:    row.QuotaBytes,
			ResetAt:       row.ResetAt,
			BillingMode:   row.BillingMode,
			TrafficSource: row.TrafficSource,
		}
	}
	return out, nil
}

// NodeTrafficCycles computes current-cycle traffic usage and quota progress for
// each requested node ID using host NIC counters (Plan A) and/or sing-box raw
// traffic (Plan B) with seamless mid-cycle hybrid stitching in "auto" mode.
func (db *DB) NodeTrafficCycles(ctx context.Context, nodeIDs []string, now time.Time) (map[string]NodeTrafficCycle, error) {
	out := make(map[string]NodeTrafficCycle, len(nodeIDs))
	if len(nodeIDs) == 0 {
		return out, nil
	}
	quotas, err := db.ListNodeTrafficQuotas(ctx)
	if err != nil {
		return nil, err
	}
	nowUTC := now.UTC()

	type nodePlan struct {
		quota   NodeTrafficQuota
		start   time.Time
		end     time.Time
	}
	plans := make(map[string]nodePlan, len(nodeIDs))
	nicWindows := make(map[string]NodeTrafficWindow)
	for _, id := range nodeIDs {
		q, ok := quotas[id]
		if !ok {
			q = defaultNodeTrafficQuota()
		}
		start, end := computeMonthlyTrafficCycle(q.ResetAt, nowUTC)
		plans[id] = nodePlan{quota: q, start: start, end: end}
		if q.TrafficSource == TrafficSourceAuto || q.TrafficSource == TrafficSourceNIC {
			nicWindows[id] = NodeTrafficWindow{Start: start, End: end}
		}
	}

	var nicSums map[string]NodeNICRangeSummary
	if len(nicWindows) > 0 {
		if db.eventStore != nil {
			nicSums, err = db.eventStore.SumNodeNICTraffic(ctx, nicWindows)
		} else {
			nicSums, err = db.sumNodeNICTrafficSQLite(ctx, nicWindows)
		}
		if err != nil {
			return nil, err
		}
	}

	sbWindows := make(map[string]NodeTrafficWindow)
	for _, id := range nodeIDs {
		plan := plans[id]
		switch plan.quota.TrafficSource {
		case TrafficSourceSingBox:
			sbWindows[id] = NodeTrafficWindow{Start: plan.start, End: plan.end}
		case TrafficSourceAuto:
			nic := nicSums[id]
			if !nic.HasData {
				sbWindows[id] = NodeTrafficWindow{Start: plan.start, End: plan.end}
			} else if nic.FirstMinute.After(plan.start.UTC().Truncate(time.Minute).Add(2 * time.Minute)) {
				// Hybrid mid-cycle transition: sing-box fills [cycleStart, firstNicMinute)
				// while NIC counters cover [firstNicMinute, cycleEnd).
				sbWindows[id] = NodeTrafficWindow{Start: plan.start, End: nic.FirstMinute}
			}
		}
	}

	var sbSums map[string]NodeSingBoxRangeSummary
	if len(sbWindows) > 0 {
		if db.eventStore != nil {
			sbSums, err = db.eventStore.SumNodeSingBoxTraffic(ctx, sbWindows)
		} else {
			sbSums, err = db.sumNodeSingBoxTrafficSQLite(ctx, sbWindows)
		}
		if err != nil {
			return nil, err
		}
	}

	for _, id := range nodeIDs {
		plan := plans[id]
		nic := nicSums[id]
		sb := sbSums[id]
		sbTotal := sb.UplinkRawBytes + sb.DownlinkRawBytes

		var rxBytes, txBytes int64
		effectiveSource := "none"
		switch plan.quota.TrafficSource {
		case TrafficSourceNIC:
			rxBytes = nic.RxBytes
			txBytes = nic.TxBytes
			if nic.HasData {
				effectiveSource = TrafficSourceNIC
			}
		case TrafficSourceSingBox:
			// On a proxy node, every forwarded byte traverses inbound and outbound once.
			rxBytes = sbTotal
			txBytes = sbTotal
			if sbTotal > 0 {
				effectiveSource = TrafficSourceSingBox
			}
		default: // TrafficSourceAuto
			if nic.HasData {
				rxBytes = nic.RxBytes + sbTotal
				txBytes = nic.TxBytes + sbTotal
				if sbTotal > 0 {
					effectiveSource = "hybrid"
				} else {
					effectiveSource = TrafficSourceNIC
				}
			} else {
				rxBytes = sbTotal
				txBytes = sbTotal
				if sbTotal > 0 {
					effectiveSource = TrafficSourceSingBox
				}
			}
		}

		usedBytes := billedTrafficBytes(plan.quota.BillingMode, rxBytes, txBytes)
		cycleDur := plan.end.Sub(plan.start)
		elapsed := nowUTC.Sub(plan.start)
		if elapsed < 0 {
			elapsed = 0
		}
		if elapsed > cycleDur {
			elapsed = cycleDur
		}
		elapsedFraction := 0.0
		if cycleDur > 0 {
			elapsedFraction = float64(elapsed) / float64(cycleDur)
		}
		projected := usedBytes
		if elapsed >= time.Hour && elapsedFraction > 0 && usedBytes > 0 {
			projected = int64(math.Round(float64(usedBytes) / elapsedFraction))
		}
		percent := 0.0
		if plan.quota.QuotaBytes > 0 {
			percent = (float64(usedBytes) / float64(plan.quota.QuotaBytes)) * 100
		}

		out[id] = NodeTrafficCycle{
			QuotaBytes:      plan.quota.QuotaBytes,
			ResetAt:         plan.quota.ResetAt,
			BillingMode:     plan.quota.BillingMode,
			TrafficSource:   plan.quota.TrafficSource,
			EffectiveSource: effectiveSource,
			CycleStart:      plan.start.Format(time.RFC3339),
			CycleEnd:        plan.end.Format(time.RFC3339),
			UsedBytes:       usedBytes,
			RxBytes:         rxBytes,
			TxBytes:         txBytes,
			ProjectedBytes:  projected,
			Percent:         percent,
			ElapsedFraction: elapsedFraction,
		}
	}
	return out, nil
}

func (db *DB) sumNodeNICTrafficSQLite(ctx context.Context, windows map[string]NodeTrafficWindow) (map[string]NodeNICRangeSummary, error) {
	out := make(map[string]NodeNICRangeSummary, len(windows))
	if len(windows) == 0 {
		return out, nil
	}
	clauses := make([]string, 0, len(windows))
	args := make([]any, 0, len(windows)*3)
	for nodeID, w := range windows {
		startMin := w.Start.UTC().Truncate(time.Minute).Format(time.RFC3339)
		endMin := w.End.UTC().Truncate(time.Minute).Format(time.RFC3339)
		if startMin >= endMin {
			continue
		}
		clauses = append(clauses, "(node_id = ? AND bucket_minute >= ? AND bucket_minute < ?)")
		args = append(args, nodeID, startMin, endMin)
	}
	if len(clauses) == 0 {
		return out, nil
	}
	rows, err := db.sql.QueryContext(ctx, `
SELECT
  node_id,
  COALESCE(SUM(rx_bytes), 0),
  COALESCE(SUM(tx_bytes), 0),
  MIN(bucket_minute)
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
			rx, tx   int64
			firstStr sql.NullString
		)
		if err := rows.Scan(&nodeID, &rx, &tx, &firstStr); err != nil {
			return nil, err
		}
		var firstMin time.Time
		if firstStr.Valid {
			firstMin, _ = time.Parse(time.RFC3339, firstStr.String)
		}
		out[nodeID] = NodeNICRangeSummary{
			RxBytes:     rx,
			TxBytes:     tx,
			FirstMinute: firstMin.UTC(),
			HasData:     firstStr.Valid,
		}
	}
	return out, rows.Err()
}

func (db *DB) sumNodeSingBoxTrafficSQLite(ctx context.Context, windows map[string]NodeTrafficWindow) (map[string]NodeSingBoxRangeSummary, error) {
	out := make(map[string]NodeSingBoxRangeSummary, len(windows))
	if len(windows) == 0 {
		return out, nil
	}
	clauses := make([]string, 0, len(windows))
	args := make([]any, 0, len(windows)*3)
	for nodeID, w := range windows {
		startStr := w.Start.UTC().Format(time.RFC3339Nano)
		endStr := w.End.UTC().Format(time.RFC3339Nano)
		if !w.Start.Before(w.End) {
			continue
		}
		clauses = append(clauses, "(node_id = ? AND observed_at >= ? AND observed_at < ?)")
		args = append(args, nodeID, startStr, endStr)
	}
	if len(clauses) == 0 {
		return out, nil
	}
	rows, err := db.sql.QueryContext(ctx, `
SELECT
  node_id,
  COALESCE(SUM(CASE WHEN direction = 'uplink' THEN raw_bytes_delta ELSE 0 END), 0),
  COALESCE(SUM(CASE WHEN direction = 'downlink' THEN raw_bytes_delta ELSE 0 END), 0)
FROM traffic_usage_deltas
WHERE `+strings.Join(clauses, " OR ")+`
GROUP BY node_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var nodeID string
		var up, down int64
		if err := rows.Scan(&nodeID, &up, &down); err != nil {
			return nil, err
		}
		out[nodeID] = NodeSingBoxRangeSummary{
			UplinkRawBytes:   up,
			DownlinkRawBytes: down,
		}
	}
	return out, rows.Err()
}
