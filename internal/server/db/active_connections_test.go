package db

import (
	"context"
	"sync"
	"testing"
	"time"
)

type fakeEventStore struct {
	mu          sync.Mutex
	inserted    []ConnectionEventRow
	traffic     []TrafficMinuteRow
	nodeNetRows []NodeNetworkTrafficMinuteRow
	retDays     int64
}

func (f *fakeEventStore) InsertConnectionEvents(_ context.Context, rows []ConnectionEventRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inserted = append(f.inserted, rows...)
	return nil
}

func (f *fakeEventStore) ListLogEventsPage(context.Context, logEventsPageParams, map[string]string, map[string]string) (int64, []LogEventDetail, error) {
	return 0, nil, nil
}

func (f *fakeEventStore) NetworkEventSeries(context.Context, logEventScope, NetworkEventSeriesGroup, Bucket, int, time.Time, time.Time, int64, map[string]string, map[string]string) (NetworkEventSeriesResult, error) {
	return NetworkEventSeriesResult{}, nil
}

func (f *fakeEventStore) NetworkEventHostCounts(context.Context, logEventScope, int64, map[string]string, map[string]string) ([]HostCount, bool, error) {
	return nil, false, nil
}

func (f *fakeEventStore) InsertTrafficMinutes(_ context.Context, rows []TrafficMinuteRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.traffic = append(f.traffic, rows...)
	return nil
}

func (f *fakeEventStore) InsertNodeNetworkTrafficMinutes(_ context.Context, rows []NodeNetworkTrafficMinuteRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nodeNetRows = append(f.nodeNetRows, rows...)
	return nil
}

func (f *fakeEventStore) SumNodeNICTraffic(_ context.Context, windows map[string]NodeTrafficWindow) (map[string]NodeNICRangeSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]NodeNICRangeSummary)
	for _, r := range f.nodeNetRows {
		w, ok := windows[r.NodeID]
		if !ok {
			continue
		}
		if r.BucketMinute.Before(w.Start.UTC().Truncate(time.Minute)) || !r.BucketMinute.Before(w.End.UTC().Truncate(time.Minute)) {
			continue
		}
		cur := out[r.NodeID]
		cur.RxBytes += r.RxBytes
		cur.TxBytes += r.TxBytes
		if !cur.HasData || r.BucketMinute.Before(cur.FirstMinute) {
			cur.FirstMinute = r.BucketMinute
		}
		cur.HasData = true
		out[r.NodeID] = cur
	}
	return out, nil
}

func (f *fakeEventStore) SumNodeSingBoxTraffic(_ context.Context, windows map[string]NodeTrafficWindow) (map[string]NodeSingBoxRangeSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]NodeSingBoxRangeSummary)
	for _, r := range f.traffic {
		w, ok := windows[r.NodeID]
		if !ok {
			continue
		}
		if r.BucketMinute.Before(w.Start.UTC().Truncate(time.Minute)) || !r.BucketMinute.Before(w.End.UTC().Truncate(time.Minute)) {
			continue
		}
		cur := out[r.NodeID]
		cur.UplinkRawBytes += r.UplinkRawBytes
		cur.DownlinkRawBytes += r.DownlinkRawBytes
		out[r.NodeID] = cur
	}
	return out, nil
}

func (f *fakeEventStore) InsertNodeSystemMetrics(context.Context, string, time.Time, SystemMetricsReport) error {
	return nil
}

func (f *fakeEventStore) NodeSystemMetricsSeries(context.Context, string, time.Time, time.Time, int64) ([]NodeMetricsPoint, error) {
	return nil, nil
}

func (f *fakeEventStore) TrafficSeries(context.Context, TrafficSeriesFilter, trafficSeriesScope, []string, map[string]string, map[string]string) (TrafficSeriesResult, error) {
	return TrafficSeriesResult{}, nil
}

func (f *fakeEventStore) SetRetentionDays(_ context.Context, days int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.retDays = days
	return nil
}

func (f *fakeEventStore) Close() error { return nil }

func (f *fakeEventStore) rows() []ConnectionEventRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]ConnectionEventRow, len(f.inserted))
	copy(out, f.inserted)
	return out
}

func TestColumnarPathBuffersActiveSessionsUntilClosedAndServesLiveView(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)
	seedNetworkEventSeriesFixture(t, ctx, store)

	fake := &fakeEventStore{}
	store.SetConnectionEventStore(fake)

	now := time.Now().UTC().Truncate(time.Millisecond)
	started := now.Add(-10 * time.Second).Format("2006-01-02T15:04:05.000Z")
	tick1 := now.Add(-5 * time.Second).Format("2006-01-02T15:04:05.000Z")
	tick2 := now.Format("2006-01-02T15:04:05.000Z")

	// Report 1: open session (ConnectionsClosed = 0) -> buffered in memory, NOT written to columnar store.
	if err := store.RecordConnectionReport(ctx, ConnectionReport{
		NodeName:    "azus",
		AgentBootID: "boot-1",
		Sequence:    1,
		WindowStart: started,
		WindowEnd:   tick1,
		ReportedAt:  tick1,
		Buckets: []ConnectionBucket{{
			ConnectionID:      "conn-live-1",
			StartedAt:         started,
			AuthName:          "alice",
			SourceIP:          "198.51.100.10",
			TargetHost:        "api.openai.com",
			TargetPort:        443,
			Domain:            "api.openai.com",
			Network:           "tcp",
			Protocol:          "tls",
			Inbound:           "vless-in",
			Outbound:          "direct",
			ConnectionsOpened: 1,
			ConnectionsClosed: 0,
			UplinkBytes:       1024,
			DownlinkBytes:     4096,
			DurationMsTotal:   5000,
			BucketStart:       started,
			WindowStart:       started,
			WindowEnd:         tick1,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if got := len(fake.rows()); got != 0 {
		t.Fatalf("expected 0 columnar rows while session is still open, got %d", got)
	}

	// Live view sees the active session with classified service label.
	active, err := store.ListActiveConnections(ctx, ActiveConnectionFilter{NodeName: "azus", Search: "openai"})
	if err != nil {
		t.Fatal(err)
	}
	if active.Total != 1 || len(active.Connections) != 1 {
		t.Fatalf("active = %+v, want 1 connection", active)
	}
	gotConn := active.Connections[0]
	if gotConn.Service != "openai" || gotConn.ServiceLabel != "OpenAI" {
		t.Fatalf("classification = %q / %q, want openai / OpenAI", gotConn.Service, gotConn.ServiceLabel)
	}
	if gotConn.UplinkBytes != 1024 || gotConn.DownlinkBytes != 4096 {
		t.Fatalf("bytes = %d / %d, want 1024 / 4096", gotConn.UplinkBytes, gotConn.DownlinkBytes)
	}

	// Report 2: session closes -> merged & flushed as ONE finalized immutable row; removed from active view.
	if err := store.RecordConnectionReport(ctx, ConnectionReport{
		NodeName:    "azus",
		AgentBootID: "boot-1",
		Sequence:    2,
		WindowStart: tick1,
		WindowEnd:   tick2,
		ReportedAt:  tick2,
		Buckets: []ConnectionBucket{{
			ConnectionID:      "conn-live-1",
			StartedAt:         started,
			AuthName:          "alice",
			SourceIP:          "198.51.100.10",
			TargetHost:        "api.openai.com",
			TargetPort:        443,
			Domain:            "api.openai.com",
			Network:           "tcp",
			Protocol:          "tls",
			Inbound:           "vless-in",
			Outbound:          "direct",
			ConnectionsOpened: 1,
			ConnectionsClosed: 1,
			UplinkBytes:       2048,
			DownlinkBytes:     9000,
			DurationMsTotal:   10000,
			BucketStart:       started,
			WindowStart:       tick1,
			WindowEnd:         tick2,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	rows := fake.rows()
	if len(rows) != 1 {
		t.Fatalf("expected 1 finalized columnar row after close, got %d", len(rows))
	}
	if rows[0].UplinkBytes != 2048 || rows[0].DownlinkBytes != 9000 || rows[0].ConnectionsClosed != 1 {
		t.Fatalf("finalized row = %+v", rows[0])
	}

	activeAfter, err := store.ListActiveConnections(ctx, ActiveConnectionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if activeAfter.Total != 0 {
		t.Fatalf("expected 0 active connections after close, got %d", activeAfter.Total)
	}

	// Report 3: another open session flushed cleanly on graceful shutdown.
	if err := store.RecordConnectionReport(ctx, ConnectionReport{
		NodeName:    "azus",
		AgentBootID: "boot-1",
		Sequence:    3,
		WindowStart: tick2,
		WindowEnd:   tick2,
		ReportedAt:  tick2,
		Buckets: []ConnectionBucket{{
			ConnectionID:      "conn-live-2",
			StartedAt:         tick2,
			AuthName:          "alice",
			SourceIP:          "198.51.100.10",
			TargetHost:        "github.com",
			TargetPort:        443,
			ConnectionsOpened: 1,
			ConnectionsClosed: 0,
			UplinkBytes:       512,
			DownlinkBytes:     1024,
			BucketStart:       tick2,
			WindowStart:       tick2,
			WindowEnd:         tick2,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.FlushActiveConnections(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(fake.rows()); got != 2 {
		t.Fatalf("expected 2 columnar rows after shutdown flush, got %d", got)
	}
}
