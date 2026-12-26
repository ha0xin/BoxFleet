//go:build !linux

package agent

func readHostNetworkCounters() (map[string]HostInterfaceCounter, error) {
	return nil, nil
}
