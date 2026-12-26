package db

import (
	"context"
	"testing"
	"time"
)

func TestRecordHeartbeatPersistsHostSpecsAndMetricsTracker(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)

	node, err := store.CreateNode(ctx, "edge-probe", "198.51.100.77")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RecordHeartbeat(ctx, Heartbeat{
		NodeName:       node.Name,
		AgentVersion:   "v0.11.0",
		SingBoxVersion: "1.14.11",
		Status:         "ok",
		HostSpecs: &HostSpecs{
			CPUModel:       "AMD EPYC 7763",
			CPUCores:       2,
			MemTotalBytes:  1024 * 1024 * 1024,
			DiskTotalBytes: 20 * 1024 * 1024 * 1024,
			Platform:       "debian 13",
			KernelVersion:  "6.12.22-amd64",
			Arch:           "amd64",
			Virtualization: "kvm",
			TCPCongestion:  "bbr",
		},
		NATProfile: &NodeNATProfile{
			ProbedAt: "2026-12-26T05:00:00Z",
			IPv4: &NATFamilyProbe{
				Available:  true,
				Direct:     false,
				NATType:    "full_cone",
				Mapping:    "endpoint_independent",
				Filtering:  "endpoint_independent",
				PublicIP:   "198.51.100.77",
				PublicPort: 45123,
				STUNServer: "stun.nextcloud.com:3478",
			},
			IPv6: &NATFamilyProbe{
				Available:  true,
				Direct:     true,
				NATType:    "open_internet",
				PublicIP:   "2001:db8::77",
				PublicPort: 45124,
				STUNServer: "stun.cloudflare.com:3478",
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	specs, err := store.ListNodeHostSpecs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	gotSpec := specs[node.ID]
	if gotSpec.CPUCores != 2 || gotSpec.TCPCongestion != "bbr" || gotSpec.Virtualization != "kvm" {
		t.Fatalf("unexpected specs: %+v", gotSpec)
	}

	nats, err := store.ListNodeNATProfiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	gotNAT, ok := nats[node.ID]
	if !ok || gotNAT.IPv4 == nil || gotNAT.IPv4.NATType != "full_cone" || gotNAT.IPv6 == nil || !gotNAT.IPv6.Direct {
		t.Fatalf("unexpected nat profile: %+v", gotNAT)
	}

	now := time.Now().UTC().Truncate(time.Second)
	for i := 0; i < 2; i++ {
		ts := now.Add(time.Duration(i-1) * 15 * time.Second).Format(time.RFC3339)
		if err := store.RecordSystemMetrics(ctx, SystemMetricsReport{
			NodeName:         node.Name,
			ObservedAt:       ts,
			CPUPercent:       float64(20 + i*10),
			MemUsedBytes:     500 * 1024 * 1024,
			MemTotalBytes:    1024 * 1024 * 1024,
			DiskUsedBytes:    4 * 1024 * 1024 * 1024,
			DiskTotalBytes:   20 * 1024 * 1024 * 1024,
			Load1:            0.42,
			UptimeSeconds:    86400,
			NetRxBytesPerSec: 1250000,
			NetTxBytesPerSec: 1200000,
			TCPConnections:   88,
			UDPConnections:   12,
			SingBoxRSSBytes:  42 * 1024 * 1024,
			SingBoxFDs:       128,
			SingBoxFDLimit:   65536,
		}); err != nil {
			t.Fatal(err)
		}
	}

	live := store.LiveNodeMetrics([]string{node.ID})
	m, ok := live[node.ID]
	if !ok {
		t.Fatalf("expected live metrics for %s", node.ID)
	}
	if m.CPUPercent != 30 || m.SingBoxFDs != 128 || m.TCPConnections != 88 {
		t.Fatalf("unexpected live metrics: %+v", m)
	}

	series, err := store.NodeMetricsSeries(ctx, node.ID, "1h")
	if err != nil {
		t.Fatal(err)
	}
	if series.Range != "1h" || series.BucketSeconds != 60 || len(series.Points) == 0 {
		t.Fatalf("unexpected metrics series: %+v", series)
	}
}
