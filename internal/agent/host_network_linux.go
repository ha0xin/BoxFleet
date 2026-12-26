//go:build linux

package agent

import (
	"os"
	"path/filepath"
	"strings"
)

// isSysfsVirtualInterface checks /sys/class/net/<iface> to determine whether the
// kernel classifies the interface as a virtual device (/sys/devices/virtual/net/).
// OpenVZ venet interfaces live under virtual/net on some kernels so they are
// explicitly allowed as WAN interfaces.
func isSysfsVirtualInterface(iface string) (virtual bool, known bool) {
	lower := strings.ToLower(strings.TrimSpace(iface))
	if strings.HasPrefix(lower, "venet") {
		return false, true
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join("/sys/class/net", iface))
	if err != nil {
		return false, false
	}
	return strings.HasPrefix(resolved, "/sys/devices/virtual/net/"), true
}

func readHostNetworkCounters() (map[string]HostInterfaceCounter, error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseProcNetDevWithFilter(f, func(iface string) bool {
		if isVirtualHostInterface(iface) {
			return true
		}
		if virtual, known := isSysfsVirtualInterface(iface); known {
			return virtual
		}
		return false
	}), nil
}
