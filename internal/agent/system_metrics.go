package agent

import (
	"bufio"
	"context"
	"io"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/haoxin/boxfleet/internal/model"
)

type systemMetricsSampler struct {
	mu              sync.Mutex
	hasCPU          bool
	lastCPUTotal    float64
	lastCPUIdle     float64
	hasNet          bool
	lastNetTime     time.Time
	lastNetCounters map[string]HostInterfaceCounter
	cachedSpecs     *model.HostSpecs
}

func (s *systemMetricsSampler) hostSpecs() *model.HostSpecs {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cachedSpecs == nil {
		specs := &model.HostSpecs{
			Arch: runtime.GOARCH,
		}
		if info, err := host.Info(); err == nil && info != nil {
			platform := strings.TrimSpace(info.Platform)
			version := strings.TrimSpace(info.PlatformVersion)
			if platform != "" && version != "" {
				specs.Platform = platform + " " + version
			} else if platform != "" {
				specs.Platform = platform
			} else {
				specs.Platform = strings.TrimSpace(info.OS)
			}
			specs.KernelVersion = strings.TrimSpace(info.KernelVersion)
			if info.KernelArch != "" {
				specs.Arch = strings.TrimSpace(info.KernelArch)
			}
			if info.VirtualizationRole == "guest" && info.VirtualizationSystem != "" {
				specs.Virtualization = strings.TrimSpace(info.VirtualizationSystem)
			} else if info.VirtualizationSystem != "" {
				specs.Virtualization = strings.TrimSpace(info.VirtualizationSystem)
			}
		}
		if cores, err := cpu.Counts(true); err == nil && cores > 0 {
			specs.CPUCores = cores
		} else {
			specs.CPUCores = runtime.NumCPU()
		}
		if infos, err := cpu.Info(); err == nil && len(infos) > 0 {
			specs.CPUModel = strings.TrimSpace(infos[0].ModelName)
		}
		if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
			specs.MemTotalBytes = vm.Total
		}
		if sm, err := mem.SwapMemory(); err == nil && sm != nil {
			specs.SwapTotalBytes = sm.Total
		}
		if du, err := disk.Usage("/"); err == nil && du != nil {
			specs.DiskTotalBytes = du.Total
		}
		s.cachedSpecs = specs
	}
	// Copy and refresh dynamic kernel sysctl (e.g. if operator enables BBR live).
	copySpecs := *s.cachedSpecs
	if cc := readTCPCongestionControl(); cc != "" {
		copySpecs.TCPCongestion = cc
	}
	return &copySpecs
}

func computeCPUPercent(prevTotal, prevIdle, currTotal, currIdle float64) float64 {
	totalDelta := currTotal - prevTotal
	idleDelta := currIdle - prevIdle
	if totalDelta <= 0 {
		return 0
	}
	busy := totalDelta - idleDelta
	if busy < 0 {
		return 0
	}
	pct := (busy / totalDelta) * 100
	if pct > 100 {
		return 100
	}
	return pct
}

func cpuTimeTotals(t cpu.TimesStat) (total, idle float64) {
	idle = t.Idle + t.Iowait
	total = t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal
	return total, idle
}

func (s *systemMetricsSampler) sampleCPUPercent() float64 {
	times, err := cpu.Times(false)
	if err != nil || len(times) == 0 {
		return 0
	}
	total, idle := cpuTimeTotals(times[0])
	if !s.hasCPU {
		s.hasCPU = true
		s.lastCPUTotal = total
		s.lastCPUIdle = idle
		return 0
	}
	pct := computeCPUPercent(s.lastCPUTotal, s.lastCPUIdle, total, idle)
	s.lastCPUTotal = total
	s.lastCPUIdle = idle
	return pct
}

func (s *systemMetricsSampler) sampleNetSpeed(now time.Time, reader func() (map[string]HostInterfaceCounter, error)) (rxPerSec, txPerSec float64) {
	if reader == nil {
		reader = readHostNetworkCounters
	}
	counters, err := reader()
	if err != nil || len(counters) == 0 {
		return 0, 0
	}
	if !s.hasNet {
		s.hasNet = true
		s.lastNetTime = now
		s.lastNetCounters = counters
		return 0, 0
	}
	elapsed := now.Sub(s.lastNetTime).Seconds()
	prev := s.lastNetCounters
	s.lastNetTime = now
	s.lastNetCounters = counters
	if elapsed <= 0.1 {
		return 0, 0
	}
	var rxDelta, txDelta int64
	for iface, cur := range counters {
		old, ok := prev[iface]
		if !ok {
			continue
		}
		dr := cur.RxBytes - old.RxBytes
		dt := cur.TxBytes - old.TxBytes
		if dr > 0 && dr <= maxSaneInterfaceDeltaBytes {
			rxDelta += dr
		}
		if dt > 0 && dt <= maxSaneInterfaceDeltaBytes {
			txDelta += dt
		}
	}
	return float64(rxDelta) / elapsed, float64(txDelta) / elapsed
}

func (s *systemMetricsSampler) sample(now time.Time, netReader func() (map[string]HostInterfaceCounter, error)) model.SystemMetricsReport {
	s.mu.Lock()
	defer s.mu.Unlock()

	report := model.SystemMetricsReport{
		ObservedAt: now.UTC().Format(time.RFC3339),
		CPUPercent: s.sampleCPUPercent(),
	}
	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		report.MemUsedBytes = vm.Used
		report.MemTotalBytes = vm.Total
	}
	if sm, err := mem.SwapMemory(); err == nil && sm != nil {
		report.SwapUsedBytes = sm.Used
		report.SwapTotalBytes = sm.Total
	}
	if du, err := disk.Usage("/"); err == nil && du != nil {
		report.DiskUsedBytes = du.Used
		report.DiskTotalBytes = du.Total
	}
	if avg, err := load.Avg(); err == nil && avg != nil {
		report.Load1 = avg.Load1
		report.Load5 = avg.Load5
		report.Load15 = avg.Load15
	}
	if uptime, err := host.Uptime(); err == nil {
		report.UptimeSeconds = uptime
	}
	report.NetRxBytesPerSec, report.NetTxBytesPerSec = s.sampleNetSpeed(now, netReader)
	report.TCPConnections, report.UDPConnections = readSocketCounts()
	report.SingBoxRSSBytes, report.SingBoxFDs, report.SingBoxFDLimit = readSingBoxProcessMetrics()
	return report
}

func (a *Agent) sampler() *systemMetricsSampler {
	a.metricsMu.Lock()
	defer a.metricsMu.Unlock()
	if a.metricsSampler == nil {
		a.metricsSampler = &systemMetricsSampler{}
	}
	return a.metricsSampler
}

func (a *Agent) ReportSystemMetrics(ctx context.Context) error {
	report := a.sampler().sample(time.Now().UTC(), a.HostNetworkReader)
	return a.postJSON(ctx, "/api/node/metrics", report)
}

// parseProcNetSockstat extracts TCP/UDP inuse counts from /proc/net/sockstat or sockstat6.
func parseProcNetSockstat(r io.Reader) (tcpInUse, udpInUse int) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 {
			continue
		}
		proto := strings.TrimSuffix(fields[0], ":")
		for i := 1; i+1 < len(fields); i += 2 {
			if fields[i] != "inuse" {
				continue
			}
			v, err := strconv.Atoi(fields[i+1])
			if err != nil || v < 0 {
				continue
			}
			switch proto {
			case "TCP", "TCP6":
				tcpInUse += v
			case "UDP", "UDP6":
				udpInUse += v
			}
		}
	}
	return tcpInUse, udpInUse
}

// parseProcStatusRSS parses VmRSS (in bytes) from /proc/<pid>/status.
func parseProcStatusRSS(r io.Reader) uint64 {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "VmRSS:") {
			continue
		}
		fields := strings.Fields(line[len("VmRSS:"):])
		if len(fields) == 0 {
			return 0
		}
		kb, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return 0
		}
		return kb * 1024
	}
	return 0
}

// parseProcLimitsMaxOpenFiles parses the soft "Max open files" limit from /proc/<pid>/limits.
func parseProcLimitsMaxOpenFiles(r io.Reader) uint64 {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "Max open files") {
			continue
		}
		fields := strings.Fields(line[len("Max open files"):])
		if len(fields) == 0 || fields[0] == "unlimited" {
			return 0
		}
		limit, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			return 0
		}
		return limit
	}
	return 0
}
