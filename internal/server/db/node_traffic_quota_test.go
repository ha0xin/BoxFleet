package db

import (
	"context"
	"testing"
	"time"
)

func TestComputeMonthlyTrafficCycleSecondPrecision(t *testing.T) {
	t.Run("exact second boundary", func(t *testing.T) {
		anchor := "2026-12-15T14:32:10Z"
		before := time.Date(2026, 12, 15, 14, 32, 9, 0, time.UTC)
		s1, e1 := computeMonthlyTrafficCycle(anchor, before)
		if s1.Format(time.RFC3339) != "2026-11-15T14:32:10Z" || e1.Format(time.RFC3339) != "2026-12-15T14:32:10Z" {
			t.Fatalf("1s before reset: got [%s, %s)", s1.Format(time.RFC3339), e1.Format(time.RFC3339))
		}
		at := time.Date(2026, 12, 15, 14, 32, 10, 0, time.UTC)
		s2, e2 := computeMonthlyTrafficCycle(anchor, at)
		if s2.Format(time.RFC3339) != "2026-12-15T14:32:10Z" || e2.Format(time.RFC3339) != "2027-01-15T14:32:10Z" {
			t.Fatalf("exact reset second: got [%s, %s)", s2.Format(time.RFC3339), e2.Format(time.RFC3339))
		}
	})

	t.Run("preserves timezone offset across month boundaries", func(t *testing.T) {
		// 1st of month 00:00:00+08:00 is previous month last day 16:00:00Z.
		// It must roll over on the 1st of each +08:00 month, never drifting to the 28th.
		anchor := "2026-01-01T00:00:00+08:00"
		now := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)
		start, end := computeMonthlyTrafficCycle(anchor, now)
		if start.Format(time.RFC3339) != "2026-02-28T16:00:00Z" {
			t.Fatalf("start = %s, want 2026-02-28T16:00:00Z (Mar 1 00:00+08)", start.Format(time.RFC3339))
		}
		if end.Format(time.RFC3339) != "2026-03-31T16:00:00Z" {
			t.Fatalf("end = %s, want 2026-03-31T16:00:00Z (Apr 1 00:00+08)", end.Format(time.RFC3339))
		}
	})

	t.Run("clamps 31st to last day of February", func(t *testing.T) {
		anchor := "2026-01-31T08:15:45Z"
		now := time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)
		start, end := computeMonthlyTrafficCycle(anchor, now)
		if start.Format(time.RFC3339) != "2026-01-31T08:15:45Z" || end.Format(time.RFC3339) != "2026-02-28T08:15:45Z" {
			t.Fatalf("Feb clamp: got [%s, %s)", start.Format(time.RFC3339), end.Format(time.RFC3339))
		}
		marchNow := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
		s2, e2 := computeMonthlyTrafficCycle(anchor, marchNow)
		if s2.Format(time.RFC3339) != "2026-02-28T08:15:45Z" || e2.Format(time.RFC3339) != "2026-03-31T08:15:45Z" {
			t.Fatalf("Mar restore: got [%s, %s)", s2.Format(time.RFC3339), e2.Format(time.RFC3339))
		}
	})
}

func TestNodeTrafficCyclesHybridAndBillingModes(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)

	node, err := store.CreateNode(ctx, "tokyo", "198.51.100.10")
	if err != nil {
		t.Fatal(err)
	}
	user, err := store.CreateProxyUser(ctx, CreateProxyUserParams{Name: "alice"})
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := store.CreateProxy(ctx, CreateProxyParams{
		NodeName:   node.Name,
		Name:       "vless-1",
		Protocol:   "vless_reality",
		Listen:     "::",
		ListenPort: 443,
		Enabled:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BindUserToNode(ctx, user.Name, node.Name); err != nil {
		t.Fatal(err)
	}
	cred, err := store.IssueVLESSRealityAccess(ctx, IssueCredentialParams{
		UserName:  user.Name,
		NodeName:  node.Name,
		ProxyName: proxy.Name,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Cycle: [2026-12-10T10:00:00Z, 2027-01-10T10:00:00Z), evaluated at Dec 20 10:00:00Z.
	resetAt := "2026-12-10T10:00:00Z"
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

	// Earlier in cycle (Dec 12): sing-box-only data (uplink 100, downlink 400 -> 500 proxy total -> 500 rx + 500 tx).
	if err := store.RecordTrafficReport(ctx, TrafficReport{
		NodeName:    node.Name,
		AgentBootID: "boot-1",
		Sequence:    1,
		ReportedAt:  "2026-12-12T10:00:00Z",
		Deltas: []TrafficDelta{
			{AuthName: cred.AuthName, Direction: "uplink", RawBytesDelta: 100, ObservedAt: "2026-12-12T10:00:00Z"},
			{AuthName: cred.AuthName, Direction: "downlink", RawBytesDelta: 400, ObservedAt: "2026-12-12T10:00:00Z"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Later in cycle (Dec 15): upgraded agent reports both sing-box AND host NIC (rx=1000, tx=3000).
	// Auto mode must stitch sing-box before Dec 15 (500 rx, 500 tx) + NIC from Dec 15 (1000 rx, 3000 tx)
	// WITHOUT double-counting the Dec 15 sing-box delta!
	if err := store.RecordTrafficReport(ctx, TrafficReport{
		NodeName:    node.Name,
		AgentBootID: "boot-1",
		Sequence:    2,
		ReportedAt:  "2026-12-15T10:00:00Z",
		Deltas: []TrafficDelta{
			{AuthName: cred.AuthName, Direction: "downlink", RawBytesDelta: 999, ObservedAt: "2026-12-15T10:00:00Z"},
		},
		HostNetwork: &HostNetworkDelta{
			RxBytesDelta: 1000,
			TxBytesDelta: 3000,
			ObservedAt:   "2026-12-15T10:00:00Z",
		},
	}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		mode       string
		source     string
		wantUsed   int64
		wantSource string
	}{
		{TrafficBillingBidirectional, TrafficSourceAuto, (500 + 1000) + (500 + 3000), "hybrid"},
		{TrafficBillingOutbound, TrafficSourceAuto, 500 + 3000, "hybrid"},
		{TrafficBillingInbound, TrafficSourceAuto, 500 + 1000, "hybrid"},
		{TrafficBillingMax, TrafficSourceAuto, 500 + 3000, "hybrid"},
		{TrafficBillingOutbound, TrafficSourceNIC, 3000, "nic"},
		{TrafficBillingInbound, TrafficSourceNIC, 1000, "nic"},
		{TrafficBillingBidirectional, TrafficSourceNIC, 4000, "nic"},
		{TrafficBillingBidirectional, TrafficSourceSingBox, 2 * (500 + 999), "sing_box"},
		{TrafficBillingOutbound, TrafficSourceSingBox, 500 + 999, "sing_box"},
	}

	for _, tc := range cases {
		_, err := store.UpdateNodeByName(ctx, node.ID, UpdateNodeParams{
			Name:   node.Name,
			Hosts:  node.Hosts,
			Status: node.Status,
			TrafficQuota: &NodeTrafficQuota{
				QuotaBytes:    10000,
				ResetAt:       resetAt,
				BillingMode:   tc.mode,
				TrafficSource: tc.source,
			},
		})
		if err != nil {
			t.Fatalf("update quota (%s/%s): %v", tc.mode, tc.source, err)
		}
		cycles, err := store.NodeTrafficCycles(ctx, []string{node.ID}, now)
		if err != nil {
			t.Fatalf("NodeTrafficCycles (%s/%s): %v", tc.mode, tc.source, err)
		}
		got := cycles[node.ID]
		if got.UsedBytes != tc.wantUsed || got.EffectiveSource != tc.wantSource {
			t.Errorf("(%s/%s): got used=%d source=%q, want used=%d source=%q",
				tc.mode, tc.source, got.UsedBytes, got.EffectiveSource, tc.wantUsed, tc.wantSource)
		}
	}
}

func TestNodeTrafficCalibrationAutoExpiresNextCycle(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)

	node, err := store.CreateNode(ctx, "calib-node", "198.51.100.55")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)
	if err := store.RecordTrafficReport(ctx, TrafficReport{
		NodeName:    node.Name,
		AgentBootID: "boot-c",
		Sequence:    1,
		ReportedAt:  nowStr,
		HostNetwork: &HostNetworkDelta{RxBytesDelta: 1000, TxBytesDelta: 2000, ObservedAt: nowStr},
	}); err != nil {
		t.Fatal(err)
	}

	// Calibrate current cycle to 5000 bytes (raw bidirectional = 3000 -> offset = +2000).
	target := int64(5000)
	if _, err := store.UpdateNodeByName(ctx, node.ID, UpdateNodeParams{
		Name:   node.Name,
		Hosts:  node.Hosts,
		Status: node.Status,
		TrafficQuota: &NodeTrafficQuota{
			QuotaBytes:          10000,
			BillingMode:         TrafficBillingBidirectional,
			TrafficSource:       TrafficSourceNIC,
			CalibratedUsedBytes: &target,
		},
	}); err != nil {
		t.Fatal(err)
	}

	cycles, err := store.NodeTrafficCycles(ctx, []string{node.ID}, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := cycles[node.ID]; got.UsedBytes != 5000 || got.CalibrationOffsetBytes != 2000 {
		t.Fatalf("calibrated cycle = %+v, want used=5000 offset=2000", got)
	}

	// Unrelated edit (no CalibratedUsedBytes, no ClearCalibration) preserves calibration.
	if _, err := store.UpdateNodeByName(ctx, node.ID, UpdateNodeParams{
		Name:   node.Name,
		Hosts:  node.Hosts,
		Status: node.Status,
		TrafficQuota: &NodeTrafficQuota{
			QuotaBytes:    20000,
			BillingMode:   TrafficBillingBidirectional,
			TrafficSource: TrafficSourceNIC,
		},
	}); err != nil {
		t.Fatal(err)
	}
	cycles2, err := store.NodeTrafficCycles(ctx, []string{node.ID}, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := cycles2[node.ID]; got.UsedBytes != 5000 || got.CalibrationOffsetBytes != 2000 {
		t.Fatalf("after quota-only edit = %+v, want preserved offset=2000", got)
	}

	// In the next billing cycle, calibration automatically expires to 0.
	nextMonth := now.AddDate(0, 1, 5)
	nextCycles, err := store.NodeTrafficCycles(ctx, []string{node.ID}, nextMonth)
	if err != nil {
		t.Fatal(err)
	}
	if got := nextCycles[node.ID]; got.UsedBytes != 0 || got.CalibrationOffsetBytes != 0 {
		t.Fatalf("next cycle = %+v, want used=0 offset=0", got)
	}

	// Explicit ClearCalibration resets offset immediately.
	if _, err := store.UpdateNodeByName(ctx, node.ID, UpdateNodeParams{
		Name:   node.Name,
		Hosts:  node.Hosts,
		Status: node.Status,
		TrafficQuota: &NodeTrafficQuota{
			QuotaBytes:       20000,
			BillingMode:      TrafficBillingBidirectional,
			TrafficSource:    TrafficSourceNIC,
			ClearCalibration: true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	cleared, err := store.NodeTrafficCycles(ctx, []string{node.ID}, now)
	if err != nil {
		t.Fatal(err)
	}
	if got := cleared[node.ID]; got.UsedBytes != 3000 || got.CalibrationOffsetBytes != 0 {
		t.Fatalf("after clear = %+v, want used=3000 offset=0", got)
	}
}
