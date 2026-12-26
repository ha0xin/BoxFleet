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

	TrafficSourceAuto     = "auto"
	TrafficSourceNIC      = "nic"
	TrafficSourceSingBox  = "sing_box"
	TrafficSourceProvider = "provider"
)

// NodeTrafficQuota configures a node's monthly traffic allowance, second-precision
// reset anchor (RFC3339 with optional timezone offset), billing direction mode,
// preferred telemetry source, and optional current-cycle calibration.
type NodeTrafficQuota struct {
	QuotaBytes             int64  `json:"quota_bytes"`
	ResetAt                string `json:"reset_at,omitempty"`
	BillingMode            string `json:"billing_mode"`
	TrafficSource          string `json:"traffic_source"`
	CalibrationOffsetBytes int64  `json:"calibration_offset_bytes,omitempty"`
	CalibrationCycleStart  string `json:"calibration_cycle_start,omitempty"`
	// CalibratedUsedBytes is an optional write-only input: when provided on update,
	// the server computes CalibrationOffsetBytes = *CalibratedUsedBytes - rawUsed
	// for the active billing cycle. It automatically expires on the next reset.
	CalibratedUsedBytes *int64 `json:"calibrated_used_bytes,omitempty"`
	// ClearCalibration explicitly removes any active calibration offset.
	ClearCalibration bool `json:"clear_calibration,omitempty"`
}

// NodeTrafficCycle is the server-computed traffic consumption for a node's
// current monthly billing cycle.
type NodeTrafficCycle struct {
	QuotaBytes             int64   `json:"quota_bytes"`
	ResetAt                string  `json:"reset_at,omitempty"`
	BillingMode            string  `json:"billing_mode"`
	TrafficSource          string  `json:"traffic_source"`
	EffectiveSource        string  `json:"effective_source"`
	CycleStart             string  `json:"cycle_start"`
	CycleEnd               string  `json:"cycle_end"`
	UsedBytes              int64   `json:"used_bytes"`
	CalibrationOffsetBytes int64   `json:"calibration_offset_bytes,omitempty"`
	RxBytes                int64   `json:"rx_bytes"`
	TxBytes                int64   `json:"tx_bytes"`
	ProjectedBytes         int64   `json:"projected_bytes"`
	Percent                float64 `json:"percent"`
	ElapsedFraction        float64 `json:"elapsed_fraction"`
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
	if raw.CalibratedUsedBytes != nil && *raw.CalibratedUsedBytes < 0 {
		return NodeTrafficQuota{}, fmt.Errorf("calibrated_used_bytes %d must not be negative", *raw.CalibratedUsedBytes)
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
		QuotaBytes:             raw.QuotaBytes,
		ResetAt:                resetAt,
		BillingMode:            mode,
		TrafficSource:          source,
		CalibrationOffsetBytes: raw.CalibrationOffsetBytes,
		CalibrationCycleStart:  strings.TrimSpace(raw.CalibrationCycleStart),
		CalibratedUsedBytes:    raw.CalibratedUsedBytes,
		ClearCalibration:       raw.ClearCalibration,
	}, nil
}

func isDefaultNodeTrafficQuota(q NodeTrafficQuota) bool {
	return q.QuotaBytes == 0 &&
		q.ResetAt == "" &&
		q.CalibrationOffsetBytes == 0 &&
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
			QuotaBytes:             row.QuotaBytes,
			ResetAt:                row.ResetAt,
			BillingMode:            row.BillingMode,
			TrafficSource:          row.TrafficSource,
			CalibrationOffsetBytes: row.CalibrationOffsetBytes,
			CalibrationCycleStart:  row.CalibrationCycleStart,
		}
	}
	return out, nil
}

// resolveNodeTrafficQuotaCalibration computes or preserves the active cycle
// calibration offset before persisting a node's traffic quota update.
func (db *DB) resolveNodeTrafficQuotaCalibration(ctx context.Context, nodeID string, next NodeTrafficQuota, now time.Time) (NodeTrafficQuota, error) {
	cycleStart, _ := computeMonthlyTrafficCycle(next.ResetAt, now.UTC())
	cycleStartStr := cycleStart.Format(time.RFC3339)

	if next.ClearCalibration {
		next.CalibrationOffsetBytes = 0
		next.CalibrationCycleStart = ""
		next.CalibratedUsedBytes = nil
		next.ClearCalibration = false
		return next, nil
	}

	if next.CalibratedUsedBytes != nil {
		rawQuota := next
		rawQuota.CalibrationOffsetBytes = 0
		rawQuota.CalibrationCycleStart = ""
		cycles, err := db.computeNodeTrafficCyclesWithQuotas(ctx, []string{nodeID}, map[string]NodeTrafficQuota{nodeID: rawQuota}, now.UTC())
		if err != nil {
			return NodeTrafficQuota{}, err
		}
		rawUsed := cycles[nodeID].UsedBytes
		offset := *next.CalibratedUsedBytes - rawUsed
		if offset == 0 {
			next.CalibrationOffsetBytes = 0
			next.CalibrationCycleStart = ""
		} else {
			next.CalibrationOffsetBytes = offset
			next.CalibrationCycleStart = cycleStartStr
		}
		next.CalibratedUsedBytes = nil
		return next, nil
	}

	// Preserve existing calibration when it still belongs to the same active cycle.
	quotas, err := db.ListNodeTrafficQuotas(ctx)
	if err != nil {
		return NodeTrafficQuota{}, err
	}
	if prev, ok := quotas[nodeID]; ok && prev.CalibrationOffsetBytes != 0 && prev.CalibrationCycleStart == cycleStartStr {
		next.CalibrationOffsetBytes = prev.CalibrationOffsetBytes
		next.CalibrationCycleStart = prev.CalibrationCycleStart
	} else {
		next.CalibrationOffsetBytes = 0
		next.CalibrationCycleStart = ""
	}
	return next, nil
}

// NodeTrafficCycles computes current-cycle traffic usage and quota progress for
// each requested node ID using host NIC counters (Plan A) and/or sing-box raw
// traffic (Plan B) with seamless mid-cycle hybrid stitching in "auto" mode.
func (db *DB) NodeTrafficCycles(ctx context.Context, nodeIDs []string, now time.Time) (map[string]NodeTrafficCycle, error) {
	if len(nodeIDs) == 0 {
		return make(map[string]NodeTrafficCycle), nil
	}
	quotas, err := db.ListNodeTrafficQuotas(ctx)
	if err != nil {
		return nil, err
	}
	return db.computeNodeTrafficCyclesWithQuotas(ctx, nodeIDs, quotas, now)
}

func (db *DB) computeNodeTrafficCyclesWithQuotas(ctx context.Context, nodeIDs []string, quotas map[string]NodeTrafficQuota, now time.Time) (map[string]NodeTrafficCycle, error) {
	out := make(map[string]NodeTrafficCycle, len(nodeIDs))
	if len(nodeIDs) == 0 {
		return out, nil
	}
	var err error
	nowUTC := now.UTC()
	providerRows, err := db.listNodeTrafficProviderRows(ctx)
	if err != nil {
		return nil, err
	}

	type nodePlan struct {
		quota          NodeTrafficQuota
		start          time.Time
		end            time.Time
		providerActive bool
		providerQuota  int64
		providerUsed   int64
		providerReset  string
	}
	plans := make(map[string]nodePlan, len(nodeIDs))
	nicWindows := make(map[string]NodeTrafficWindow)
	for _, id := range nodeIDs {
		q, ok := quotas[id]
		if !ok {
			q = defaultNodeTrafficQuota()
		}
		var (
			start, end     time.Time
			providerActive bool
			providerQuota  int64
			providerUsed   int64
			providerReset  string
		)
		if prov, ok := providerRows[id]; ok && strings.TrimSpace(prov.LastSyncedAt) != "" && (prov.ProviderQuotaBytes > 0 || strings.TrimSpace(prov.ProviderResetAt) != "") {
			providerQuota = prov.ProviderQuotaBytes
			providerUsed = prov.ProviderUsedBytes
			providerReset = strings.TrimSpace(prov.ProviderResetAt)
			if providerReset != "" {
				if parsedReset, parseErr := time.Parse(time.RFC3339, providerReset); parseErr == nil {
					if nowUTC.Before(parsedReset.UTC()) {
						end = parsedReset.UTC()
						start = previousMonthResetUTC(end)
						providerActive = true
					} else {
						start, end = computeMonthlyTrafficCycle(providerReset, nowUTC)
					}
				} else {
					start, end = computeMonthlyTrafficCycle(q.ResetAt, nowUTC)
					providerActive = true
				}
			} else {
				start, end = computeMonthlyTrafficCycle(q.ResetAt, nowUTC)
				providerActive = true
			}
		} else {
			start, end = computeMonthlyTrafficCycle(q.ResetAt, nowUTC)
		}
		plans[id] = nodePlan{
			quota:          q,
			start:          start,
			end:            end,
			providerActive: providerActive,
			providerQuota:  providerQuota,
			providerUsed:   providerUsed,
			providerReset:  providerReset,
		}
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

		cycleStartStr := plan.start.Format(time.RFC3339)
		quotaBytes := plan.quota.QuotaBytes
		resetAt := plan.quota.ResetAt
		billingMode := plan.quota.BillingMode
		var appliedOffset int64
		var usedBytes int64
		if plan.providerQuota > 0 {
			quotaBytes = plan.providerQuota
		}
		if plan.providerReset != "" {
			resetAt = plan.providerReset
		}
		if plan.providerActive {
			billingMode = TrafficBillingBidirectional
			usedBytes = max(int64(0), plan.providerUsed)
			effectiveSource = TrafficSourceProvider
		} else {
			rawUsedBytes := billedTrafficBytes(billingMode, rxBytes, txBytes)
			if plan.quota.CalibrationOffsetBytes != 0 && plan.quota.CalibrationCycleStart == cycleStartStr {
				appliedOffset = plan.quota.CalibrationOffsetBytes
			}
			usedBytes = max(int64(0), rawUsedBytes+appliedOffset)
		}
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
		if quotaBytes > 0 {
			percent = (float64(usedBytes) / float64(quotaBytes)) * 100
		}

		out[id] = NodeTrafficCycle{
			QuotaBytes:             quotaBytes,
			ResetAt:                resetAt,
			BillingMode:            billingMode,
			TrafficSource:          plan.quota.TrafficSource,
			EffectiveSource:        effectiveSource,
			CycleStart:             cycleStartStr,
			CycleEnd:               plan.end.Format(time.RFC3339),
			UsedBytes:              usedBytes,
			CalibrationOffsetBytes: appliedOffset,
			RxBytes:                rxBytes,
			TxBytes:                txBytes,
			ProjectedBytes:         projected,
			Percent:                percent,
			ElapsedFraction:        elapsedFraction,
		}
	}
	return out, nil
}

func previousMonthResetUTC(endUTC time.Time) time.Time {
	y, mo, anchorDay := endUTC.Date()
	hour, minute, second := endUTC.Clock()
	prevFirst := time.Date(y, mo-1, 1, 0, 0, 0, 0, time.UTC)
	py, pmo, _ := prevFirst.Date()
	lastDay := time.Date(py, pmo+1, 0, 0, 0, 0, 0, time.UTC).Day()
	day := min(anchorDay, lastDay)
	return time.Date(py, pmo, day, hour, minute, second, 0, time.UTC)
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
