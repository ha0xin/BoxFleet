//go:build !linux

package agent

func readTCPCongestionControl() string {
	return ""
}

func readSocketCounts() (tcpCount, udpCount int) {
	return 0, 0
}

func readSingBoxProcessMetrics() (rssBytes uint64, fds int, fdLimit uint64) {
	return 0, 0, 0
}
