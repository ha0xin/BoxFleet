//go:build linux

package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func readTCPCongestionControl() string {
	raw, err := os.ReadFile("/proc/sys/net/ipv4/tcp_congestion_control")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func readSocketCounts() (tcpCount, udpCount int) {
	for _, path := range []string{"/proc/net/sockstat", "/proc/net/sockstat6"} {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		t, u := parseProcNetSockstat(f)
		_ = f.Close()
		tcpCount += t
		udpCount += u
	}
	return tcpCount, udpCount
}

// readSingBoxProcessMetrics inspects only the sing-box process under /proc so
// edge nodes avoid full process-table allocations.
func readSingBoxProcessMetrics() (rssBytes uint64, fds int, fdLimit uint64) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, 0, 0
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if _, err := strconv.Atoi(name); err != nil {
			continue
		}
		comm, err := os.ReadFile(filepath.Join("/proc", name, "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != "sing-box" {
			continue
		}
		if statusFile, err := os.Open(filepath.Join("/proc", name, "status")); err == nil {
			rssBytes += parseProcStatusRSS(statusFile)
			_ = statusFile.Close()
		}
		if fdEntries, err := os.ReadDir(filepath.Join("/proc", name, "fd")); err == nil {
			fds += len(fdEntries)
		}
		if limitsFile, err := os.Open(filepath.Join("/proc", name, "limits")); err == nil {
			if limit := parseProcLimitsMaxOpenFiles(limitsFile); limit > fdLimit {
				fdLimit = limit
			}
			_ = limitsFile.Close()
		}
	}
	return rssBytes, fds, fdLimit
}
