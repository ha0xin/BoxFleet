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
	raw, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		return nil, err
	}
	out := parseProcNetDevWithFilter(strings.NewReader(string(raw)), func(iface string) bool {
		if isVirtualHostInterface(iface) {
			return true
		}
		if virtual, known := isSysfsVirtualInterface(iface); known {
			return virtual
		}
		return false
	})
	if len(out) == 0 {
		// LXC/container guests mount their primary eth0 under /sys/devices/virtual/net/.
		// Fall back to prefix-based filtering when sysfs excludes every interface.
		out = parseProcNetDev(strings.NewReader(string(raw)))
	}
	return out, nil
}
