//go:build linux

package agent

import "os"

func readHostNetworkCounters() (map[string]HostInterfaceCounter, error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseProcNetDev(f), nil
}
