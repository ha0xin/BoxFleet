package agent

import (
	"math"
	"strings"
	"testing"
	"time"
)

func TestParseProcNetSockstat(t *testing.T) {
	v4 := `sockets: used 215
TCP: inuse 42 orphan 0 tw 18 alloc 55 mem 4
UDP: inuse 9 mem 2
UDPLITE: inuse 0
RAW: inuse 0
FRAG: inuse 0 memory 0
`
	v6 := `TCP6: inuse 17
UDP6: inuse 5
UDPLITE6: inuse 0
RAW6: inuse 1
FRAG6: inuse 0 memory 0
`
	t4, u4 := parseProcNetSockstat(strings.NewReader(v4))
	t6, u6 := parseProcNetSockstat(strings.NewReader(v6))
	if t4+t6 != 59 || u4+u6 != 14 {
		t.Fatalf("got tcp=%d udp=%d, want tcp=59 udp=14", t4+t6, u4+u6)
	}
}

func TestParseProcStatusAndLimits(t *testing.T) {
	status := `Name:	sing-box
State:	S (sleeping)
VmPeak:	  120000 kB
VmRSS:	   45056 kB
Threads:	8
`
	if rss := parseProcStatusRSS(strings.NewReader(status)); rss != 45056*1024 {
		t.Fatalf("VmRSS = %d, want %d", rss, 45056*1024)
	}

	limits := `Limit                     Soft Limit           Hard Limit           Units     
Max cpu time              unlimited            unlimited            seconds   
Max open files            65536                524288               files     
`
	if lim := parseProcLimitsMaxOpenFiles(strings.NewReader(limits)); lim != 65536 {
		t.Fatalf("Max open files = %d, want 65536", lim)
	}
}

func TestComputeCPUPercentAndNetSpeed(t *testing.T) {
	if got := computeCPUPercent(100, 80, 200, 150); math.Abs(got-30.0) > 0.01 {
		t.Fatalf("cpu percent = %.2f, want 30.0", got)
	}

	s := &systemMetricsSampler{}
	t0 := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	seq := 0
	reader := func() (map[string]HostInterfaceCounter, error) {
		seq++
		if seq == 1 {
			return map[string]HostInterfaceCounter{"eth0": {RxBytes: 1000, TxBytes: 2000}}, nil
		}
		return map[string]HostInterfaceCounter{"eth0": {RxBytes: 16000, TxBytes: 32000}}, nil
	}
	rx0, tx0 := s.sampleNetSpeed(t0, reader)
	if rx0 != 0 || tx0 != 0 {
		t.Fatalf("baseline speed = (%v, %v), want (0, 0)", rx0, tx0)
	}
	rx1, tx1 := s.sampleNetSpeed(t0.Add(15*time.Second), reader)
	if math.Abs(rx1-1000) > 0.01 || math.Abs(tx1-2000) > 0.01 {
		t.Fatalf("speed = (%.2f, %.2f), want (1000, 2000)", rx1, tx1)
	}
}
