package db

import (
	"context"
	"testing"
	"time"
)

func TestNetworkEventRetentionSettings(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)

	days, err := store.NetworkEventRetentionDays(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if days != DefaultNetworkEventRetentionDays {
		t.Fatalf("default retention days = %d, want %d", days, DefaultNetworkEventRetentionDays)
	}

	if err := store.SetNetworkEventRetentionDays(ctx, 30); err != nil {
		t.Fatal(err)
	}
	settings, err := store.AdminSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.NetworkEventRetentionDays != 30 {
		t.Fatalf("settings = %#v", settings)
	}

	if err := store.SetNetworkEventRetentionDays(ctx, 0); err == nil {
		t.Fatal("expected invalid retention value to fail")
	}
}

func TestDeleteExpiredConnectionEvents(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)
	seedTrafficFixture(t, ctx, store)
	if err := store.SetConnectionEventRetentionDays(ctx, 90); err != nil {
		t.Fatal(err)
	}

	oldEnd := time.Now().UTC().AddDate(0, 0, -120).Format(time.RFC3339)
	recentEnd := time.Now().UTC().AddDate(0, 0, -10).Format(time.RFC3339)
	if err := store.RecordConnectionReport(ctx, ConnectionReport{
		NodeName:    "azus",
		Sequence:    1,
		AgentBootID: "retention-boot",
		WindowStart: recentEnd,
		WindowEnd:   recentEnd,
		ReportedAt:  recentEnd,
		Buckets: []ConnectionBucket{{
			AuthName:          "vless-39090@alice",
			SourceIP:          "115.27.221.55",
			TargetHost:        "old.example.com",
			TargetPort:        443,
			ConnectionsOpened: 1,
			BucketStart:       oldEnd,
			WindowStart:       oldEnd,
			WindowEnd:         oldEnd,
		}, {
			AuthName:          "vless-39090@alice",
			SourceIP:          "115.27.221.55",
			TargetHost:        "recent.example.com",
			TargetPort:        443,
			ConnectionsOpened: 1,
			BucketStart:       recentEnd,
			WindowStart:       recentEnd,
			WindowEnd:         recentEnd,
		}},
	}); err != nil {
		t.Fatal(err)
	}

	page, err := store.ListLogEventsPage(ctx, LogEventFilter{UserName: "alice", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Events) != 1 || page.Events[0].TargetHost != "recent.example.com" {
		t.Fatalf("events after retention cleanup = %#v", page)
	}
}
