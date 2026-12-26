package db

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestKiwiVMTrafficProviderConfigureSyncAndCycle(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)

	node, err := store.CreateNode(ctx, "bwh", "67.230.167.42")
	if err != nil {
		t.Fatal(err)
	}

	nextReset := time.Date(2027, 1, 15, 5, 0, 0, 0, time.UTC)
	var (
		failNext atomic.Bool
		calls    atomic.Int32
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/getServiceInfo" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("veid") != "123456" || r.URL.Query().Get("api_key") != "private_secret_key" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":   700005,
				"message": "Authentication failure",
			})
			return
		}
		if failNext.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error":                   0,
			"plan":                    "vps-20g-1024m-1000g-dc6",
			"plan_monthly_data":       int64(1000 * 1024 * 1024 * 1024),
			"monthly_data_multiplier": 0.5,
			"data_counter":            int64(250 * 1024 * 1024 * 1024),
			"data_next_reset":         nextReset.Unix(),
			"node_location":           "US, California",
			"node_datacenter":         "US: Los Angeles, California (DC6 CT CN2GIA-E)",
			"suspended":               false,
		})
	}))
	defer srv.Close()

	store.kiwiVMBaseURL = srv.URL
	store.providerHTTPClient = srv.Client()

	// Invalid key fails immediately without leaking key.
	_, err = store.ConfigureNodeTrafficProvider(ctx, node.ID, NodeTrafficProviderInput{
		Provider: TrafficProviderKiwiVM,
		VEID:     "123456",
		APIKey:   "wrong_secret_999",
	})
	if err == nil || !strings.Contains(err.Error(), "700005") {
		t.Fatalf("expected kiwivm auth error, got %v", err)
	}
	if strings.Contains(err.Error(), "wrong_secret_999") {
		t.Fatalf("error leaked api_key: %v", err)
	}

	// Valid configuration validates and syncs immediately with multiplier applied.
	status, err := store.ConfigureNodeTrafficProvider(ctx, node.ID, NodeTrafficProviderInput{
		Provider: TrafficProviderKiwiVM,
		VEID:     "123456",
		APIKey:   "private_secret_key",
	})
	if err != nil {
		t.Fatal(err)
	}
	wantQuota := int64(500 * 1024 * 1024 * 1024)
	wantUsed := int64(125 * 1024 * 1024 * 1024)
	if status.QuotaBytes != wantQuota || status.UsedBytes != wantUsed {
		t.Fatalf("expected quota=%d used=%d, got quota=%d used=%d", wantQuota, wantUsed, status.QuotaBytes, status.UsedBytes)
	}
	if status.ResetAt != nextReset.Format(time.RFC3339) || !status.HasAPIKey || status.VEID != "123456" {
		t.Fatalf("unexpected status: %+v", status)
	}
	if status.DataMultiplier != 0.5 || !strings.Contains(status.NodeDatacenter, "DC6") {
		t.Fatalf("unexpected metadata: %+v", status)
	}

	// Re-saving without api_key preserves saved secret and avoids unnecessary call.
	beforeCalls := calls.Load()
	status2, err := store.ConfigureNodeTrafficProvider(ctx, node.ID, NodeTrafficProviderInput{
		Provider: TrafficProviderKiwiVM,
		VEID:     "123456",
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != beforeCalls || !status2.HasAPIKey {
		t.Fatalf("expected unchanged creds to skip redundant HTTP call (calls %d -> %d)", beforeCalls, calls.Load())
	}

	// NodeTrafficCycles uses authoritative provider snapshot during active cycle.
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cycles, err := store.NodeTrafficCycles(ctx, []string{node.ID}, now)
	if err != nil {
		t.Fatal(err)
	}
	cycle := cycles[node.ID]
	if cycle.EffectiveSource != TrafficSourceProvider || cycle.QuotaBytes != wantQuota || cycle.UsedBytes != wantUsed {
		t.Fatalf("unexpected cycle: %+v", cycle)
	}
	if cycle.CycleEnd != nextReset.Format(time.RFC3339) || cycle.CycleStart != "2026-12-15T05:00:00Z" {
		t.Fatalf("unexpected cycle bounds: %s .. %s", cycle.CycleStart, cycle.CycleEnd)
	}
	if cycle.Percent < 24.9 || cycle.Percent > 25.1 {
		t.Fatalf("expected ~25%%, got %.2f%%", cycle.Percent)
	}

	// Failed sync records last_error while preserving last good snapshot.
	failNext.Store(true)
	_, err = store.SyncNodeTrafficProvider(ctx, node.ID)
	if err == nil {
		t.Fatal("expected HTTP 502 error")
	}
	providers, err := store.ListNodeTrafficProviders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if providers[node.ID].LastError == "" || providers[node.ID].UsedBytes != wantUsed {
		t.Fatalf("expected error recorded while preserving snapshot: %+v", providers[node.ID])
	}

	// Clearing provider removes the row and reverts to standard accounting.
	cleared, err := store.ConfigureNodeTrafficProvider(ctx, node.ID, NodeTrafficProviderInput{Provider: "none"})
	if err != nil || cleared != nil {
		t.Fatalf("expected cleared provider, got status=%+v err=%v", cleared, err)
	}
	cyclesAfter, err := store.NodeTrafficCycles(ctx, []string{node.ID}, now)
	if err != nil {
		t.Fatal(err)
	}
	if cyclesAfter[node.ID].EffectiveSource == TrafficSourceProvider {
		t.Fatalf("expected provider source cleared, got %+v", cyclesAfter[node.ID])
	}
}
