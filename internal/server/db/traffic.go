package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/haoxin/boxfleet/internal/id"
	"github.com/haoxin/boxfleet/internal/model"
	store "github.com/haoxin/boxfleet/internal/server/store/sqlc"
	"github.com/mattn/go-sqlite3"
)

const (
	SettingTrafficDeltaRetentionDays = "traffic_delta_retention_days"
	DefaultTrafficDeltaRetentionDays = int64(180)
	trafficDeltaPruneInterval        = 5 * time.Minute
)

type TrafficReport = model.TrafficReport
type TrafficDelta = model.TrafficDelta
type HostNetworkDelta = model.HostNetworkDelta

func (db *DB) TrafficDeltaRetentionDays(ctx context.Context) (int64, error) {
	value, err := db.settingInt(ctx, SettingTrafficDeltaRetentionDays, DefaultTrafficDeltaRetentionDays)
	if err != nil {
		return 0, err
	}
	if value < 1 || value > MaxRetentionDays {
		return DefaultTrafficDeltaRetentionDays, nil
	}
	return value, nil
}

type TrafficSummary struct {
	UserName      string
	Direction     string
	RawBytes      int64
	BillableBytes int64
}

func (db *DB) RecordTrafficReport(ctx context.Context, report TrafficReport) error {
	node, err := db.GetNode(ctx, report.NodeName)
	if err != nil {
		return err
	}
	reportedAt := report.ReportedAt
	if reportedAt == "" {
		reportedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	reportID, err := id.New("tr")
	if err != nil {
		return err
	}
	// Columnar (ClickHouse) path: persist minutely traffic into ClickHouse
	// SummingMergeTree without writing to SQLite's traffic_usage_deltas, while
	// keeping traffic_reports (idempotency) and traffic_usage_totals (40-row
	// authoritative billing totals) inside SQLite.
	if db.eventStore != nil {
		if _, existingErr := db.q.GetTrafficReportBySequence(ctx, store.GetTrafficReportBySequenceParams{
			NodeID:      node.ID,
			AgentBootID: report.AgentBootID,
			Sequence:    report.Sequence,
		}); existingErr == nil {
			return nil
		}
		type resolvedDelta struct {
			proxyUserID string
			proxyID     string
			direction   string
			raw         int64
			billable    int64
			observedAt  time.Time
		}
		nowTime := time.Now().UTC()
		resolved := make([]resolvedDelta, 0, len(report.Deltas))
		minuteRows := make([]TrafficMinuteRow, 0, len(report.Deltas))
		for _, delta := range report.Deltas {
			if delta.RawBytesDelta <= 0 {
				continue
			}
			if delta.Direction != "uplink" && delta.Direction != "downlink" {
				return fmt.Errorf("unsupported traffic direction %q", delta.Direction)
			}
			credential, err := db.q.GetTrafficCredentialByNodeAuthName(ctx, store.GetTrafficCredentialByNodeAuthNameParams{
				NodeName: node.Name,
				AuthName: delta.AuthName,
			})
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				return err
			}
			obsStr := delta.ObservedAt
			if obsStr == "" {
				obsStr = reportedAt
			}
			obsTime := parseInstantOrNow(obsStr, nowTime)
			// Guard ClickHouse partitions against an unsynchronized node clock
			// that drifted far into the past or future.
			if skew := nowTime.Sub(obsTime); skew > 5*time.Minute || skew < -5*time.Minute {
				obsTime = nowTime
			}
			billable := int64(math.Ceil(float64(delta.RawBytesDelta) * credential.EffectiveMultiplier))
			resolved = append(resolved, resolvedDelta{
				proxyUserID: credential.ProxyUserID,
				proxyID:     credential.ProxyID,
				direction:   delta.Direction,
				raw:         delta.RawBytesDelta,
				billable:    billable,
				observedAt:  obsTime,
			})
			row := TrafficMinuteRow{
				BucketMinute: obsTime.Truncate(time.Minute),
				NodeID:       node.ID,
				ProxyUserID:  credential.ProxyUserID,
				ProxyID:      credential.ProxyID,
			}
			if delta.Direction == "uplink" {
				row.UplinkRawBytes = delta.RawBytesDelta
				row.UplinkBillableBytes = billable
			} else {
				row.DownlinkRawBytes = delta.RawBytesDelta
				row.DownlinkBillableBytes = billable
			}
			minuteRows = append(minuteRows, row)
		}
		if len(minuteRows) > 0 {
			if err := db.eventStore.InsertTrafficMinutes(ctx, minuteRows); err != nil {
				return err
			}
		}
		if report.HostNetwork != nil && (report.HostNetwork.RxBytesDelta > 0 || report.HostNetwork.TxBytesDelta > 0) {
			obsStr := report.HostNetwork.ObservedAt
			if obsStr == "" {
				obsStr = reportedAt
			}
			obsTime := parseInstantOrNow(obsStr, nowTime)
			if skew := nowTime.Sub(obsTime); skew > 5*time.Minute || skew < -5*time.Minute {
				obsTime = nowTime
			}
			if err := db.eventStore.InsertNodeNetworkTrafficMinutes(ctx, []NodeNetworkTrafficMinuteRow{{
				BucketMinute: obsTime.UTC().Truncate(time.Minute),
				NodeID:       node.ID,
				RxBytes:      max(0, report.HostNetwork.RxBytesDelta),
				TxBytes:      max(0, report.HostNetwork.TxBytesDelta),
			}}); err != nil {
				return err
			}
		}
		return db.withTx(ctx, func(q *store.Queries) error {
			if err := q.CreateTrafficReport(ctx, store.CreateTrafficReportParams{
				ID:          reportID,
				NodeID:      node.ID,
				Sequence:    report.Sequence,
				AgentBootID: report.AgentBootID,
				ReportedAt:  reportedAt,
			}); err != nil {
				if isSQLiteUniqueConstraint(err) {
					return nil
				}
				return err
			}
			for _, item := range resolved {
				if err := q.UpsertTrafficUsageTotal(ctx, store.UpsertTrafficUsageTotalParams{
					ProxyUserID:        item.proxyUserID,
					Direction:          item.direction,
					RawBytesDelta:      item.raw,
					BillableBytesDelta: item.billable,
				}); err != nil {
					return err
				}
			}
			return nil
		})
	}

	var pruneCutoff string
	if db.shouldPruneTrafficDeltas(time.Now().UTC()) {
		retentionDays, err := db.TrafficDeltaRetentionDays(ctx)
		if err != nil {
			return err
		}
		if parsed, parseErr := time.Parse(time.RFC3339Nano, reportedAt); parseErr == nil {
			pruneCutoff = parsed.UTC().Add(-time.Duration(retentionDays) * 24 * time.Hour).Format(time.RFC3339Nano)
		}
	}
	return db.withTx(ctx, func(q *store.Queries) error {
		if err := q.CreateTrafficReport(ctx, store.CreateTrafficReportParams{
			ID:          reportID,
			NodeID:      node.ID,
			Sequence:    report.Sequence,
			AgentBootID: report.AgentBootID,
			ReportedAt:  reportedAt,
		}); err != nil {
			if isSQLiteUniqueConstraint(err) {
				if _, existingErr := q.GetTrafficReportBySequence(ctx, store.GetTrafficReportBySequenceParams{
					NodeID:      node.ID,
					AgentBootID: report.AgentBootID,
					Sequence:    report.Sequence,
				}); existingErr == nil {
					return nil
				}
			}
			return err
		}
		for _, delta := range report.Deltas {
			if delta.RawBytesDelta <= 0 {
				continue
			}
			if delta.Direction != "uplink" && delta.Direction != "downlink" {
				return fmt.Errorf("unsupported traffic direction %q", delta.Direction)
			}
			credential, err := q.GetTrafficCredentialByNodeAuthName(ctx, store.GetTrafficCredentialByNodeAuthNameParams{
				NodeName: node.Name,
				AuthName: delta.AuthName,
			})
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					continue
				}
				return err
			}
			observedAt := delta.ObservedAt
			if observedAt == "" {
				observedAt = reportedAt
			}
			deltaID, err := id.New("td")
			if err != nil {
				return err
			}
			billable := int64(math.Ceil(float64(delta.RawBytesDelta) * credential.EffectiveMultiplier))
			if err := q.CreateTrafficUsageDelta(ctx, store.CreateTrafficUsageDeltaParams{
				ID:                  deltaID,
				ReportID:            reportID,
				NodeID:              node.ID,
				ProxyUserID:         credential.ProxyUserID,
				ProxyID:             sql.NullString{String: credential.ProxyID, Valid: true},
				AuthName:            delta.AuthName,
				Direction:           delta.Direction,
				RawBytesDelta:       delta.RawBytesDelta,
				EffectiveMultiplier: credential.EffectiveMultiplier,
				BillableBytesDelta:  billable,
				CounterValue:        delta.CounterValue,
				CounterEpoch:        delta.CounterEpoch,
				ObservedAt:          observedAt,
			}); err != nil {
				return err
			}
			if err := q.UpsertTrafficUsageTotal(ctx, store.UpsertTrafficUsageTotalParams{
				ProxyUserID:        credential.ProxyUserID,
				Direction:          delta.Direction,
				RawBytesDelta:      delta.RawBytesDelta,
				BillableBytesDelta: billable,
			}); err != nil {
				return err
			}
		}
		if report.HostNetwork != nil && (report.HostNetwork.RxBytesDelta > 0 || report.HostNetwork.TxBytesDelta > 0) {
			obsStr := report.HostNetwork.ObservedAt
			if obsStr == "" {
				obsStr = reportedAt
			}
			obsTime := parseInstantOrNow(obsStr, time.Now().UTC())
			if err := q.UpsertNodeNetworkTrafficMinute(ctx, store.UpsertNodeNetworkTrafficMinuteParams{
				NodeID:       node.ID,
				BucketMinute: obsTime.UTC().Truncate(time.Minute).Format(time.RFC3339),
				RxBytes:      max(0, report.HostNetwork.RxBytesDelta),
				TxBytes:      max(0, report.HostNetwork.TxBytesDelta),
			}); err != nil {
				return err
			}
		}
		if pruneCutoff != "" {
			if err := q.DeleteTrafficUsageDeltasBefore(ctx, pruneCutoff); err != nil {
				return err
			}
			if report.HostNetwork != nil {
				if err := q.DeleteNodeNetworkTrafficMinutesBefore(ctx, pruneCutoff); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (db *DB) shouldPruneTrafficDeltas(now time.Time) bool {
	if db.lastTrafficDeltaPruneUnix == nil {
		return true
	}
	nowUnix := now.Unix()
	prev := db.lastTrafficDeltaPruneUnix.Load()
	if prev != 0 && nowUnix-prev < int64(trafficDeltaPruneInterval.Seconds()) {
		return false
	}
	return db.lastTrafficDeltaPruneUnix.CompareAndSwap(prev, nowUnix)
}

func isSQLiteUniqueConstraint(err error) bool {
	var sqliteErr sqlite3.Error
	if errors.As(err, &sqliteErr) {
		return sqliteErr.ExtendedCode == sqlite3.ErrConstraintUnique || sqliteErr.Code == sqlite3.ErrConstraint
	}
	return false
}

func (db *DB) SumTrafficByUser(ctx context.Context, userName string) ([]TrafficSummary, error) {
	rows, err := db.q.SumTrafficByUser(ctx, normalizeName(userName))
	if err != nil {
		return nil, err
	}
	out := make([]TrafficSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, TrafficSummary{
			UserName:      row.UserName,
			Direction:     row.Direction,
			RawBytes:      row.RawBytes,
			BillableBytes: row.BillableBytes,
		})
	}
	return out, nil
}

func (db *DB) SumTrafficByAllUsers(ctx context.Context) ([]TrafficSummary, error) {
	rows, err := db.q.SumTrafficByAllUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]TrafficSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, TrafficSummary{
			UserName:      row.UserName,
			Direction:     row.Direction,
			RawBytes:      row.RawBytes,
			BillableBytes: row.BillableBytes,
		})
	}
	return out, nil
}
