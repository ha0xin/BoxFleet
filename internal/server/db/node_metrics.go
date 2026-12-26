package db

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/haoxin/boxfleet/internal/model"
)

type HostSpecs = model.HostSpecs
type SystemMetricsReport = model.SystemMetricsReport
type NATFamilyProbe = model.NATFamilyProbe
type NodeNATProfile = model.NodeNATProfile

const (
	nodeMetricsRingCapacity = 240 // 1 hour at 15s intervals when ClickHouse is disabled
	nodeLiveMetricsMaxAge   = 3 * time.Minute
)

// NodeMetricsPoint is one server-bucketed telemetry point for Node Detail trend charts.
type NodeMetricsPoint struct {
	BucketStart      time.Time `json:"bucket_start"`
	CPUPercent       float64   `json:"cpu_percent"`
	MemUsedBytes     uint64    `json:"mem_used_bytes"`
	MemTotalBytes    uint64    `json:"mem_total_bytes"`
	DiskUsedBytes    uint64    `json:"disk_used_bytes"`
	DiskTotalBytes   uint64    `json:"disk_total_bytes"`
	Load1            float64   `json:"load1"`
	NetRxBytesPerSec float64   `json:"net_rx_bytes_per_sec"`
	NetTxBytesPerSec float64   `json:"net_tx_bytes_per_sec"`
	TCPConnections   int       `json:"tcp_connections"`
	UDPConnections   int       `json:"udp_connections"`
	SingBoxRSSBytes  uint64    `json:"sing_box_rss_bytes"`
	SingBoxFDs       int       `json:"sing_box_fds"`
}

// NodeMetricsSeriesResult is the response payload for GET /api/admin/nodes/{node}/metrics.
type NodeMetricsSeriesResult struct {
	Range         string             `json:"range"`
	BucketSeconds int64              `json:"bucket_seconds"`
	Points        []NodeMetricsPoint `json:"points"`
}

type nodeMetricsSample struct {
	observedAt time.Time
	report     SystemMetricsReport
}

// NodeMetricsTracker holds each node's latest live probe snapshot in memory
// (zero SQLite write amplification on 15s telemetry) plus a bounded 1h ring
// buffer as fallback when ClickHouse is not configured.
type NodeMetricsTracker struct {
	mu      sync.RWMutex
	latest  map[string]nodeMetricsSample
	history map[string][]nodeMetricsSample
}

func newNodeMetricsTracker() *NodeMetricsTracker {
	return &NodeMetricsTracker{
		latest:  make(map[string]nodeMetricsSample),
		history: make(map[string][]nodeMetricsSample),
	}
}

func (t *NodeMetricsTracker) record(nodeID string, observedAt time.Time, report SystemMetricsReport) {
	if t == nil {
		return
	}
	sample := nodeMetricsSample{
		observedAt: observedAt.UTC(),
		report:     report,
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.latest[nodeID] = sample
	ring := append(t.history[nodeID], sample)
	if len(ring) > nodeMetricsRingCapacity {
		ring = ring[len(ring)-nodeMetricsRingCapacity:]
	}
	t.history[nodeID] = ring
}

func (t *NodeMetricsTracker) snapshot(nodeIDs []string, now time.Time, maxAge time.Duration) map[string]SystemMetricsReport {
	out := make(map[string]SystemMetricsReport, len(nodeIDs))
	if t == nil || len(nodeIDs) == 0 {
		return out
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	cutoff := now.UTC().Add(-maxAge)
	for _, id := range nodeIDs {
		sample, ok := t.latest[id]
		if !ok || sample.observedAt.Before(cutoff) {
			continue
		}
		out[id] = sample.report
	}
	return out
}

func (t *NodeMetricsTracker) series(nodeID string, start, end time.Time, bucketSeconds int64) []NodeMetricsPoint {
	if t == nil || bucketSeconds <= 0 {
		return nil
	}
	t.mu.RLock()
	samples := append([]nodeMetricsSample(nil), t.history[nodeID]...)
	t.mu.RUnlock()
	if len(samples) == 0 {
		return nil
	}
	type acc struct {
		count        int
		cpu          float64
		memUsed      float64
		memTotal     float64
		diskUsed     float64
		diskTotal    float64
		load1        float64
		rx           float64
		tx           float64
		tcp          float64
		udp          float64
		singBoxRSS   float64
		singBoxFDs   float64
	}
	buckets := make(map[int64]*acc)
	for _, s := range samples {
		if s.observedAt.Before(start) || s.observedAt.After(end) {
			continue
		}
		key := (s.observedAt.Unix() / bucketSeconds) * bucketSeconds
		a := buckets[key]
		if a == nil {
			a = &acc{}
			buckets[key] = a
		}
		a.count++
		a.cpu += s.report.CPUPercent
		a.memUsed += float64(s.report.MemUsedBytes)
		a.memTotal += float64(s.report.MemTotalBytes)
		a.diskUsed += float64(s.report.DiskUsedBytes)
		a.diskTotal += float64(s.report.DiskTotalBytes)
		a.load1 += s.report.Load1
		a.rx += s.report.NetRxBytesPerSec
		a.tx += s.report.NetTxBytesPerSec
		a.tcp += float64(s.report.TCPConnections)
		a.udp += float64(s.report.UDPConnections)
		a.singBoxRSS += float64(s.report.SingBoxRSSBytes)
		a.singBoxFDs += float64(s.report.SingBoxFDs)
	}
	keys := make([]int64, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	points := make([]NodeMetricsPoint, 0, len(keys))
	for _, k := range keys {
		a := buckets[k]
		n := float64(a.count)
		points = append(points, NodeMetricsPoint{
			BucketStart:      time.Unix(k, 0).UTC(),
			CPUPercent:       a.cpu / n,
			MemUsedBytes:     uint64(math.Round(a.memUsed / n)),
			MemTotalBytes:    uint64(math.Round(a.memTotal / n)),
			DiskUsedBytes:    uint64(math.Round(a.diskUsed / n)),
			DiskTotalBytes:   uint64(math.Round(a.diskTotal / n)),
			Load1:            a.load1 / n,
			NetRxBytesPerSec: a.rx / n,
			NetTxBytesPerSec: a.tx / n,
			TCPConnections:   int(math.Round(a.tcp / n)),
			UDPConnections:   int(math.Round(a.udp / n)),
			SingBoxRSSBytes:  uint64(math.Round(a.singBoxRSS / n)),
			SingBoxFDs:       int(math.Round(a.singBoxFDs / n)),
		})
	}
	return points
}

func sanitizeSystemMetrics(report SystemMetricsReport, observedAt time.Time) SystemMetricsReport {
	report.ObservedAt = observedAt.UTC().Format(time.RFC3339)
	if math.IsNaN(report.CPUPercent) || math.IsInf(report.CPUPercent, 0) || report.CPUPercent < 0 {
		report.CPUPercent = 0
	} else if report.CPUPercent > 100 {
		report.CPUPercent = 100
	}
	if math.IsNaN(report.Load1) || math.IsInf(report.Load1, 0) || report.Load1 < 0 {
		report.Load1 = 0
	}
	if math.IsNaN(report.Load5) || math.IsInf(report.Load5, 0) || report.Load5 < 0 {
		report.Load5 = 0
	}
	if math.IsNaN(report.Load15) || math.IsInf(report.Load15, 0) || report.Load15 < 0 {
		report.Load15 = 0
	}
	if math.IsNaN(report.NetRxBytesPerSec) || math.IsInf(report.NetRxBytesPerSec, 0) || report.NetRxBytesPerSec < 0 {
		report.NetRxBytesPerSec = 0
	}
	if math.IsNaN(report.NetTxBytesPerSec) || math.IsInf(report.NetTxBytesPerSec, 0) || report.NetTxBytesPerSec < 0 {
		report.NetTxBytesPerSec = 0
	}
	if report.TCPConnections < 0 {
		report.TCPConnections = 0
	}
	if report.UDPConnections < 0 {
		report.UDPConnections = 0
	}
	if report.SingBoxFDs < 0 {
		report.SingBoxFDs = 0
	}
	return report
}

func (db *DB) RecordSystemMetrics(ctx context.Context, report SystemMetricsReport) error {
	node, err := db.GetNode(ctx, report.NodeName)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	obsTime := parseInstantOrNow(report.ObservedAt, now)
	if skew := now.Sub(obsTime); skew > 5*time.Minute || skew < -5*time.Minute {
		obsTime = now
	}
	report.NodeName = node.Name
	clean := sanitizeSystemMetrics(report, obsTime)
	db.liveMetrics.record(node.ID, obsTime, clean)
	if db.eventStore != nil {
		return db.eventStore.InsertNodeSystemMetrics(ctx, node.ID, obsTime, clean)
	}
	return nil
}

func (db *DB) LiveNodeMetrics(nodeIDs []string) map[string]SystemMetricsReport {
	return db.liveMetrics.snapshot(nodeIDs, time.Now().UTC(), nodeLiveMetricsMaxAge)
}

func (db *DB) ListNodeHostSpecs(ctx context.Context) (map[string]HostSpecs, error) {
	rows, err := db.q.ListNodeHostSpecs(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]HostSpecs, len(rows))
	for _, row := range rows {
		out[row.NodeID] = HostSpecs{
			CPUModel:       row.CpuModel,
			CPUCores:       int(row.CpuCores),
			MemTotalBytes:  uint64(max(int64(0), row.MemTotalBytes)),
			SwapTotalBytes: uint64(max(int64(0), row.SwapTotalBytes)),
			DiskTotalBytes: uint64(max(int64(0), row.DiskTotalBytes)),
			Platform:       row.Platform,
			KernelVersion:  row.KernelVersion,
			Arch:           row.Arch,
			Virtualization: row.Virtualization,
			TCPCongestion:  row.TcpCongestion,
		}
	}
	return out, nil
}

func (db *DB) ListNodeNATProfiles(ctx context.Context) (map[string]NodeNATProfile, error) {
	rows, err := db.q.ListNodeNATProfiles(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]NodeNATProfile, len(rows))
	for _, row := range rows {
		var profile NodeNATProfile
		if err := json.Unmarshal([]byte(row.ProfileJson), &profile); err != nil {
			continue
		}
		if profile.ProbedAt == "" {
			profile.ProbedAt = row.ProbedAt
		}
		out[row.NodeID] = profile
	}
	return out, nil
}

func parseNodeMetricsRange(raw string) (rangeKey string, span time.Duration, bucketSeconds int64, err error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "1h":
		return "1h", time.Hour, 60, nil
	case "6h":
		return "6h", 6 * time.Hour, 300, nil
	case "24h":
		return "24h", 24 * time.Hour, 900, nil
	case "7d":
		return "7d", 7 * 24 * time.Hour, 3600, nil
	default:
		return "", 0, 0, fmt.Errorf("unsupported metrics range %q (use 1h, 6h, 24h, or 7d)", raw)
	}
}

func (db *DB) NodeMetricsSeries(ctx context.Context, nodeRef, rawRange string) (NodeMetricsSeriesResult, error) {
	rangeKey, span, bucketSeconds, err := parseNodeMetricsRange(rawRange)
	if err != nil {
		return NodeMetricsSeriesResult{}, err
	}
	node, err := db.GetNode(ctx, nodeRef)
	if err != nil {
		return NodeMetricsSeriesResult{}, err
	}
	end := time.Now().UTC()
	start := end.Add(-span)

	var points []NodeMetricsPoint
	if db.eventStore != nil {
		points, err = db.eventStore.NodeSystemMetricsSeries(ctx, node.ID, start, end, bucketSeconds)
		if err != nil {
			return NodeMetricsSeriesResult{}, err
		}
	} else {
		points = db.liveMetrics.series(node.ID, start, end, bucketSeconds)
	}
	if points == nil {
		points = []NodeMetricsPoint{}
	}
	return NodeMetricsSeriesResult{
		Range:         rangeKey,
		BucketSeconds: bucketSeconds,
		Points:        points,
	}, nil
}
