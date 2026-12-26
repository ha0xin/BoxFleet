package agent

import (
	"bufio"
	"io"
	"strconv"
	"strings"

	"github.com/haoxin/boxfleet/internal/model"
)

// HostInterfaceCounter stores cumulative kernel RX/TX byte counters for one
// physical host network interface.
type HostInterfaceCounter struct {
	RxBytes int64 `json:"rx_bytes"`
	TxBytes int64 `json:"tx_bytes"`
}

var excludedHostInterfacePrefixes = []string{
	"lo",
	"docker",
	"veth",
	"br-",
	"virbr",
	"cni",
	"flannel",
	"cali",
	"tun",
	"tap",
	"wg",
	"tailscale",
	"zt",
	"dummy",
	"sit",
	"gre",
	"ip6tnl",
	"ip6gre",
	"kube",
	"podman",
	"lxc",
	"lxd",
	"warp",
	"utun",
	"ifb",
}

func isVirtualHostInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || lower == "lo" {
		return true
	}
	for _, prefix := range excludedHostInterfacePrefixes {
		if prefix == "lo" {
			continue
		}
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

// maxSaneInterfaceDeltaBytes guards against driver counter bugs emitting
// impossible single-interval jumps (1 TiB within one polling cycle).
const maxSaneInterfaceDeltaBytes = int64(1) << 40

// parseProcNetDev parses Linux /proc/net/dev output into per-interface RX/TX
// byte counters, skipping loopback and common virtual/container interfaces.
func parseProcNetDev(r io.Reader) map[string]HostInterfaceCounter {
	return parseProcNetDevWithFilter(r, isVirtualHostInterface)
}

func parseProcNetDevWithFilter(r io.Reader, skip func(string) bool) map[string]HostInterfaceCounter {
	out := make(map[string]HostInterfaceCounter)
	scanner := bufio.NewScanner(r)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		if lineNo <= 2 {
			continue
		}
		line := strings.TrimSpace(scanner.Text())
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		iface := strings.TrimSpace(line[:colon])
		if skip != nil && skip(iface) {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 10 {
			continue
		}
		rx, err1 := strconv.ParseInt(fields[0], 10, 64)
		tx, err2 := strconv.ParseInt(fields[8], 10, 64)
		if err1 != nil || err2 != nil || rx < 0 || tx < 0 {
			continue
		}
		out[iface] = HostInterfaceCounter{
			RxBytes: rx,
			TxBytes: tx,
		}
	}
	return out
}

// computeHostNetworkDelta updates state's per-interface baseline and returns
// the aggregated RX/TX byte deltas since the previous observation. On the very
// first observation (or first observation of a newly seen interface), it only
// establishes the baseline to avoid reporting lifetime OS boot counters as a
// single spike.
func computeHostNetworkDelta(state *State, current map[string]HostInterfaceCounter, observedAt string) *model.HostNetworkDelta {
	if len(current) == 0 {
		return nil
	}
	if state.HostNetworkCounters == nil {
		state.HostNetworkCounters = make(map[string]HostInterfaceCounter, len(current))
	}
	if !state.HostNetworkInitialized {
		for iface, counter := range current {
			state.HostNetworkCounters[iface] = counter
		}
		state.HostNetworkInitialized = true
		return nil
	}
	var totalRxDelta, totalTxDelta, totalRxCounter, totalTxCounter int64
	for iface, counter := range current {
		totalRxCounter += counter.RxBytes
		totalTxCounter += counter.TxBytes
		prev, seen := state.HostNetworkCounters[iface]
		state.HostNetworkCounters[iface] = counter
		if !seen {
			// New interface appeared: establish baseline without spiking.
			continue
		}
		rxDelta := counter.RxBytes - prev.RxBytes
		if rxDelta < 0 {
			// Counter reset (host reboot or driver reload).
			rxDelta = counter.RxBytes
		}
		if rxDelta > maxSaneInterfaceDeltaBytes {
			rxDelta = 0
		}
		txDelta := counter.TxBytes - prev.TxBytes
		if txDelta < 0 {
			txDelta = counter.TxBytes
		}
		if txDelta > maxSaneInterfaceDeltaBytes {
			txDelta = 0
		}
		totalRxDelta += rxDelta
		totalTxDelta += txDelta
	}
	// Prune interfaces that disappeared so state stays compact.
	for iface := range state.HostNetworkCounters {
		if _, exists := current[iface]; !exists {
			delete(state.HostNetworkCounters, iface)
		}
	}
	if totalRxDelta == 0 && totalTxDelta == 0 {
		return nil
	}
	return &model.HostNetworkDelta{
		RxBytesDelta: totalRxDelta,
		TxBytesDelta: totalTxDelta,
		RxCounter:    totalRxCounter,
		TxCounter:    totalTxCounter,
		ObservedAt:   observedAt,
	}
}
