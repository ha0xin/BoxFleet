package db

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestPublishConfigAndApplyStatus(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)
	if _, err := store.CreateNode(ctx, "azus", "203.0.113.10"); err != nil {
		t.Fatal(err)
	}
	published, err := store.PublishConfig(ctx, "azus", []byte(`{"inbounds":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !published.Created || published.ConfigVersion.Version != 1 {
		t.Fatalf("published = %#v", published)
	}
	status, err := store.GetNodeConfigStatus(ctx, "azus")
	if err != nil {
		t.Fatal(err)
	}
	if status.TargetVersion.Int64 != 1 || status.LastApplyStatus != "pending" {
		t.Fatalf("status = %#v", status)
	}
	if err := store.RecordApplyResult(ctx, ApplyResult{
		NodeName:        "azus",
		ConfigVersionID: published.ConfigVersion.ID,
		ConfigHash:      published.ConfigVersion.ConfigHash,
		Status:          "applied",
	}); err != nil {
		t.Fatal(err)
	}
	status, err = store.GetNodeConfigStatus(ctx, "azus")
	if err != nil {
		t.Fatal(err)
	}
	if status.CurrentVersion.Int64 != 1 || status.LastApplyStatus != "applied" {
		t.Fatalf("status = %#v", status)
	}
}

func TestTrafficAndLogReports(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)
	seedTrafficFixture(t, ctx, store)
	if err := store.RecordTrafficReport(ctx, TrafficReport{
		NodeName:    "azus",
		Sequence:    1,
		AgentBootID: "boot",
		Deltas: []TrafficDelta{{
			AuthName:      "vless-39090@alice",
			Direction:     "downlink",
			RawBytesDelta: 1024,
			CounterValue:  2048,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	summary, err := store.SumTrafficByUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(summary) != 1 || summary[0].RawBytes != 1024 {
		t.Fatalf("summary = %#v", summary)
	}
	if err := store.RecordTrafficReport(ctx, TrafficReport{
		NodeName:    "azus",
		Sequence:    1,
		AgentBootID: "boot",
		Deltas: []TrafficDelta{{
			AuthName:      "vless-39090@alice",
			Direction:     "downlink",
			RawBytesDelta: 1024,
			CounterValue:  2048,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	summary, err = store.SumTrafficByUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(summary) != 1 || summary[0].RawBytes != 1024 {
		t.Fatalf("duplicate report changed summary = %#v", summary)
	}
	if err := store.RecordTrafficReport(ctx, TrafficReport{
		NodeName:    "azus",
		Sequence:    2,
		AgentBootID: "boot",
		Deltas: []TrafficDelta{{
			AuthName:      "deleted-access",
			Direction:     "downlink",
			RawBytesDelta: 2048,
			CounterValue:  4096,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordTrafficReport(ctx, TrafficReport{
		NodeName:    "azus",
		Sequence:    3,
		AgentBootID: "boot",
		Deltas: []TrafficDelta{{
			AuthName:      "deleted-access",
			Direction:     "downlink",
			RawBytesDelta: 2048,
			CounterValue:  4096,
		}, {
			AuthName:      "vless-39090@alice",
			Direction:     "uplink",
			RawBytesDelta: 512,
			CounterValue:  512,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	summary, err = store.SumTrafficByUser(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if len(summary) != 2 {
		t.Fatalf("summary after stale auth = %#v", summary)
	}
	byDirection := make(map[string]int64)
	for _, row := range summary {
		byDirection[row.Direction] = row.RawBytes
	}
	if byDirection["downlink"] != 1024 || byDirection["uplink"] != 512 {
		t.Fatalf("summary after stale auth = %#v", summary)
	}
}

func seedTrafficFixture(t *testing.T, ctx context.Context, store *DB) {
	t.Helper()
	if err := store.SetConnectionEventRetentionDays(ctx, MaxConnectionEventRetentionDays); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateProxyUser(ctx, CreateProxyUserParams{Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateNode(ctx, "azus", "203.0.113.10"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateProxy(ctx, CreateProxyParams{
		NodeName:   "azus",
		Name:       "vless-39090",
		Protocol:   ProtocolVLESSReality,
		Listen:     "0.0.0.0",
		ListenPort: 39090,
		Transport:  TransportTCP,
		Enabled:    true,
		SettingsJSON: `{
			"server_name": "www.amazon.com",
			"reality_private_key": "private-key",
			"reality_public_key": "public-key",
			"short_id": "01234567",
			"handshake_server": "www.amazon.com",
			"handshake_port": 443
		}`,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BindUserToNode(ctx, "alice", "azus"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.IssueVLESSRealityCredential(ctx, IssueCredentialParams{
		UserName:  "alice",
		NodeName:  "azus",
		ProxyName: "vless-39090",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestRecordHeartbeatActivatesPendingNode(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)
	if _, err := store.CreateNode(ctx, "azus", "203.0.113.10"); err != nil {
		t.Fatal(err)
	}
	// Bootstrap-enrolled nodes are pending until their agent checks in.
	if err := store.SetNodeStatus(ctx, "azus", "pending"); err != nil {
		t.Fatal(err)
	}

	// First authenticated heartbeat completes enrollment.
	if err := store.RecordHeartbeat(ctx, Heartbeat{NodeName: "azus", Status: "ok"}); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetNode(ctx, "azus")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "active" {
		t.Fatalf("status after heartbeat = %q, want active", got.Status)
	}

	// A disabled node still heartbeats (paused) and must not self-reactivate.
	if err := store.SetNodeStatus(ctx, "azus", "disabled"); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordHeartbeat(ctx, Heartbeat{NodeName: "azus", Status: "disabled"}); err != nil {
		t.Fatal(err)
	}
	got, err = store.GetNode(ctx, "azus")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "disabled" {
		t.Fatalf("disabled node reactivated to %q", got.Status)
	}
}

func TestRecordHeartbeatRetainsOnlyLatestPerNode(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)
	for _, name := range []string{"azus", "edge"} {
		if _, err := store.CreateNode(ctx, name, "203.0.113.10"); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.RecordHeartbeat(ctx, Heartbeat{
		NodeName:     "azus",
		AgentVersion: "v1",
		Status:       "ok",
		MemoryBytes:  1,
		ReportedAt:   "2026-07-22T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordHeartbeat(ctx, Heartbeat{
		NodeName:     "edge",
		AgentVersion: "edge-v1",
		Status:       "ok",
		ReportedAt:   "2026-07-22T00:00:30Z",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordHeartbeat(ctx, Heartbeat{
		NodeName:     "azus",
		AgentVersion: "v2",
		Status:       "disabled",
		MemoryBytes:  2,
		ReportedAt:   "2026-07-22T00:01:00Z",
	}); err != nil {
		t.Fatal(err)
	}

	var count int
	if err := store.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM node_heartbeats`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("heartbeat rows = %d, want one per node (2)", count)
	}

	latest, err := store.q.LatestNodeHeartbeatByNodeName(ctx, "azus")
	if err != nil {
		t.Fatal(err)
	}
	if latest.AgentVersion != "v2" || latest.Status != "disabled" || latest.MemoryBytes != 2 || latest.ReportedAt != "2026-07-22T00:01:00Z" {
		t.Fatalf("latest heartbeat = %#v", latest)
	}

	var foreignKeyViolation string
	err = store.sql.QueryRowContext(ctx, `PRAGMA foreign_key_check`).Scan(&foreignKeyViolation)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("foreign key check returned violation %q: %v", foreignKeyViolation, err)
	}
}

func TestPromotePendingNodeToActiveOnlyAffectsPending(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)
	if _, err := store.CreateNode(ctx, "azus", "203.0.113.10"); err != nil {
		t.Fatal(err)
	}
	// CreateNode makes an active node: the conditional promote must be a no-op,
	// which is what makes RecordHeartbeat race-safe (a node disabled between the
	// GetNode read and the promote is not reactivated).
	if rows, err := store.q.PromotePendingNodeToActive(ctx, "azus"); err != nil || rows != 0 {
		t.Fatalf("promote on active node: rows=%d err=%v, want 0 rows", rows, err)
	}
	if err := store.SetNodeStatus(ctx, "azus", "pending"); err != nil {
		t.Fatal(err)
	}
	if rows, err := store.q.PromotePendingNodeToActive(ctx, "azus"); err != nil || rows != 1 {
		t.Fatalf("promote on pending node: rows=%d err=%v, want 1 row", rows, err)
	}
}
