package agent

import (
	"strings"
	"testing"
)

func TestParseProcNetDevFiltersVirtualInterfaces(t *testing.T) {
	sample := `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo: 1234567   1000    0    0    0     0          0         0  1234567   1000    0    0    0     0       0          0
  eth0: 5000000   4000    0    0    0     0          0         0  9000000   5000    0    0    0     0       0          0
 ens18: 1000000    800    0    0    0     0          0         0  2000000    900    0    0    0     0       0          0
docker0: 999999    100    0    0    0     0          0         0   888888    100    0    0    0     0       0          0
veth12ab: 77777     50    0    0    0     0          0         0    66666     50    0    0    0     0       0          0
   wg0: 555555     20    0    0    0     0          0         0   444444     20    0    0    0     0       0          0
tailscale0: 44444   10    0    0    0     0          0         0    33333     10    0    0    0     0       0          0
`
	got := parseProcNetDev(strings.NewReader(sample))
	if len(got) != 2 {
		t.Fatalf("got %d interfaces (%v), want 2 (eth0, ens18)", len(got), got)
	}
	if got["eth0"] != (HostInterfaceCounter{RxBytes: 5000000, TxBytes: 9000000}) {
		t.Fatalf("eth0 = %+v", got["eth0"])
	}
	if got["ens18"] != (HostInterfaceCounter{RxBytes: 1000000, TxBytes: 2000000}) {
		t.Fatalf("ens18 = %+v", got["ens18"])
	}
}

func TestComputeHostNetworkDeltaBaselineAndReboot(t *testing.T) {
	state := &State{}
	// First sample establishes baseline without emitting a spike.
	d1 := computeHostNetworkDelta(state, map[string]HostInterfaceCounter{
		"eth0": {RxBytes: 100_000, TxBytes: 200_000},
	}, "2026-12-26T00:00:00Z")
	if d1 != nil {
		t.Fatalf("first sample should return nil delta, got %+v", d1)
	}
	if !state.HostNetworkInitialized {
		t.Fatalf("expected HostNetworkInitialized=true")
	}

	// Normal increment.
	d2 := computeHostNetworkDelta(state, map[string]HostInterfaceCounter{
		"eth0": {RxBytes: 101_500, TxBytes: 204_000},
	}, "2026-12-26T00:00:15Z")
	if d2 == nil || d2.RxBytesDelta != 1500 || d2.TxBytesDelta != 4000 {
		t.Fatalf("second sample delta = %+v, want rx=1500 tx=4000", d2)
	}

	// Counter reset after host reboot (values drop below previous).
	d3 := computeHostNetworkDelta(state, map[string]HostInterfaceCounter{
		"eth0": {RxBytes: 800, TxBytes: 1200},
	}, "2026-12-26T00:05:00Z")
	if d3 == nil || d3.RxBytesDelta != 800 || d3.TxBytesDelta != 1200 {
		t.Fatalf("reboot delta = %+v, want rx=800 tx=1200", d3)
	}

	// Bogus driver spike (>1 TiB in one interval) is ignored safely.
	d4 := computeHostNetworkDelta(state, map[string]HostInterfaceCounter{
		"eth0": {RxBytes: 800 + maxSaneInterfaceDeltaBytes + 1, TxBytes: 1200 + 500},
	}, "2026-12-26T00:05:15Z")
	if d4 == nil || d4.RxBytesDelta != 0 || d4.TxBytesDelta != 500 {
		t.Fatalf("insane spike delta = %+v, want rx=0 tx=500", d4)
	}
}
