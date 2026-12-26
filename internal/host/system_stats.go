package host

import (
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	gohost "github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"

	"anyremote/internal/protocol"
)

const (
	statsLeast = 800 * time.Millisecond // devices asking within it get the same answer
	statsStale = 8 * time.Second        // rates over longer say little of now: measured anew
	statsFirst = 400 * time.Millisecond // how long the first is measured
)

// systemStats measures how busy the computer is. Nothing runs between questions.
type systemStats struct {
	mu   sync.Mutex
	was  statsCount
	last protocol.SystemStats
}

// statsCount is what the system counts up from its start.
type statsCount struct {
	at         time.Time
	busy, all  float64 // seconds, all cores together
	down, up   uint64
	interfaces int
}

func countStats() statsCount {
	n := statsCount{at: time.Now()}
	if ts, err := cpu.Times(false); err == nil && len(ts) > 0 {
		t := ts[0]
		idle := t.Idle + t.Iowait
		n.busy = t.User + t.System + t.Nice + t.Irq + t.Softirq + t.Steal // Guest is in User
		n.all = n.busy + idle
	}
	if list, err := net.IOCounters(true); err == nil {
		for _, i := range list {
			if realInterface(i.Name) {
				n.down += i.BytesRecv
				n.up += i.BytesSent
				n.interfaces++
			}
		}
	}
	return n
}

// realInterface leaves out the ones whose traffic is inside the computer, or goes out through another
// one again: loopback, VPNs, bridges of virtual machines.
func realInterface(name string) bool {
	name = strings.ToLower(name)
	for _, p := range []string{"lo", "utun", "tun", "tap", "wg", "gif", "stf", "awdl", "llw", "anpi", "anri", "bridge", "br-", "virbr", "veth", "docker", "vmnet", "vmenet", "vnic", "vethernet", "cni", "flannel", "tailscale", "zt"} {
		if strings.HasPrefix(name, p) && !strings.HasPrefix(name, "local area") {
			return false
		}
	}
	return !strings.Contains(name, "loopback") && !strings.Contains(name, "tailscale") && !strings.Contains(name, "wireguard")
}

// statsBetween is how busy it was from one count to the next.
func statsBetween(from, to statsCount) (cpuPercent float64, down, up uint64) {
	if d := to.all - from.all; d > 0 {
		cpuPercent = min(max((to.busy-from.busy)/d*100, 0), 100)
	}
	secs := to.at.Sub(from.at).Seconds()
	rate := func(a, b uint64) uint64 { // a counter that went back began anew
		if b < a || secs <= 0 || from.interfaces != to.interfaces {
			return 0
		}
		return uint64(float64(b-a) / secs)
	}
	return cpuPercent, rate(from.down, to.down), rate(from.up, to.up)
}

func (s *systemStats) now() protocol.SystemStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	age := time.Since(s.was.at)
	if age < statsLeast && s.last.MemTotal > 0 {
		return s.last
	}
	if age > statsStale {
		s.was = countStats()
		time.Sleep(statsFirst)
	}
	n := countStats()
	out := protocol.SystemStats{Cores: runtime.NumCPU()}
	out.CPU, out.NetDown, out.NetUp = statsBetween(s.was, n)
	if m, err := mem.VirtualMemory(); err == nil {
		out.MemUsed, out.MemTotal = m.Used, m.Total
	}
	if d, err := disk.Usage(systemDisk()); err == nil {
		out.DiskUsed, out.DiskTotal = d.Total-min(d.Free, d.Total), d.Total
	}
	if up, err := gohost.Uptime(); err == nil {
		out.Uptime = up
	}
	s.was, s.last = n, out
	return out
}

func systemDisk() string {
	if runtime.GOOS != "windows" {
		return "/"
	}
	if d := os.Getenv("SystemDrive"); d != "" {
		return d + `\`
	}
	return `C:\`
}

func (c *clientConn) sendSystemStats(reqID string) {
	env, _ := protocol.NewEnvelope(protocol.MsgSystemStats, reqID, c.srv.stats.now())
	_ = c.sendEnvelope(env)
}
