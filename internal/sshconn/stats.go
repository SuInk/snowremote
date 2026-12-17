package sshconn

import (
	"bufio"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Stats sampling, as Rayon shows it: how the server of an open shell is doing, read from /proc over
// the same connection (an exec channel beside the shell), so it needs no second sign-in.

type statsPrev struct {
	mu     sync.Mutex
	idle   uint64
	all    uint64
	rx, tx uint64
	at     time.Time
}

// Stats reads the server's usage once. CPU and network rates come from the change since the
// previous call, so the first call has CPU -1 and no rates. It blocks for a round trip.
func (s *Session) Stats() Stats {
	now := time.Now()
	fail := func(err error) Stats { return Stats{Error: err.Error(), At: now.UnixMilli(), CPU: -1} }
	select {
	case <-s.done:
		return Stats{Error: "连接已断开", At: now.UnixMilli(), CPU: -1}
	default:
	}
	sess, err := s.client.NewSession()
	if err != nil {
		return fail(err)
	}
	out, err := sess.Output(statsScript)
	_ = sess.Close()
	if err != nil && len(out) == 0 {
		return fail(err)
	}
	p := parseStats(string(out))
	p.At = now.UnixMilli()
	p.OK = true
	p.CPU = -1

	pv := &s.prev
	pv.mu.Lock()
	defer pv.mu.Unlock()
	if pv.all > 0 && p.cpuAll > pv.all {
		p.CPU = max(0, min(100, 100*(1-float64(p.cpuIdle-pv.idle)/float64(p.cpuAll-pv.all))))
	}
	if !pv.at.IsZero() {
		if dt := now.Sub(pv.at).Seconds(); dt > 0 && p.RxTotal >= pv.rx && p.TxTotal >= pv.tx {
			p.RxRate = float64(p.RxTotal-pv.rx) / dt
			p.TxRate = float64(p.TxTotal-pv.tx) / dt
		}
	}
	pv.idle, pv.all, pv.rx, pv.tx, pv.at = p.cpuIdle, p.cpuAll, p.RxTotal, p.TxTotal, now
	return p.Stats
}

// Stats is how a server is doing, as Rayon shows it.
type Stats struct {
	OK        bool    `json:"ok"`
	Error     string  `json:"error,omitempty"`
	Hostname  string  `json:"hostname,omitempty"`
	System    string  `json:"system,omitempty"`
	Linux     bool    `json:"linux"` // the figures below come from /proc, so only Linux has them
	Uptime    float64 `json:"uptime_s"`
	CPU       float64 `json:"cpu"` // 0–100, over the last interval; -1 before the second sample
	Cores     int     `json:"cores"`
	Load1     float64 `json:"load1"`
	Load5     float64 `json:"load5"`
	Load15    float64 `json:"load15"`
	MemTotal  uint64  `json:"mem_total"` // bytes
	MemUsed   uint64  `json:"mem_used"`
	SwapTotal uint64  `json:"swap_total"`
	SwapUsed  uint64  `json:"swap_used"`
	DiskTotal uint64  `json:"disk_total"` // of /
	DiskUsed  uint64  `json:"disk_used"`
	RxRate    float64 `json:"rx_rate"` // bytes a second, all interfaces but lo
	TxRate    float64 `json:"tx_rate"`
	RxTotal   uint64  `json:"rx_total"`
	TxTotal   uint64  `json:"tx_total"`
	At        int64   `json:"at"` // unix ms
}

const statsScript = `uname -sr; echo @@; hostname; echo @@; cat /proc/stat 2>/dev/null | grep '^cpu'; echo @@; cat /proc/meminfo 2>/dev/null; echo @@; cat /proc/loadavg 2>/dev/null; echo @@; df -kP / 2>/dev/null | tail -1; echo @@; cat /proc/net/dev 2>/dev/null; echo @@; cat /proc/uptime 2>/dev/null`

type parsed struct {
	Stats
	cpuIdle, cpuAll uint64
}

func parseStats(out string) parsed {
	var p parsed
	parts := strings.Split(out, "@@\n")
	get := func(i int) string {
		if i < len(parts) {
			return strings.TrimSpace(parts[i])
		}
		return ""
	}
	p.System = get(0)
	p.Hostname = get(1)
	p.Linux = strings.HasPrefix(p.System, "Linux")

	sc := bufio.NewScanner(strings.NewReader(get(2)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 {
			continue
		}
		if f[0] == "cpu" {
			var all uint64
			for i, x := range f[1:] {
				n, _ := strconv.ParseUint(x, 10, 64)
				if i < 8 { // guest time is already counted in user
					all += n
				}
				if i == 3 || i == 4 { // idle, iowait
					p.cpuIdle += n
				}
			}
			p.cpuAll = all
		} else if strings.HasPrefix(f[0], "cpu") {
			p.Cores++
		}
	}

	mem := map[string]uint64{}
	sc = bufio.NewScanner(strings.NewReader(get(3)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 {
			n, _ := strconv.ParseUint(f[1], 10, 64)
			mem[strings.TrimSuffix(f[0], ":")] = n * 1024
		}
	}
	p.MemTotal = mem["MemTotal"]
	if avail, ok := mem["MemAvailable"]; ok && p.MemTotal >= avail {
		p.MemUsed = p.MemTotal - avail
	} else if free := mem["MemFree"] + mem["Buffers"] + mem["Cached"]; p.MemTotal >= free {
		p.MemUsed = p.MemTotal - free
	}
	p.SwapTotal = mem["SwapTotal"]
	if p.SwapTotal >= mem["SwapFree"] {
		p.SwapUsed = p.SwapTotal - mem["SwapFree"]
	}

	if f := strings.Fields(get(4)); len(f) >= 3 {
		p.Load1, _ = strconv.ParseFloat(f[0], 64)
		p.Load5, _ = strconv.ParseFloat(f[1], 64)
		p.Load15, _ = strconv.ParseFloat(f[2], 64)
	}
	if f := strings.Fields(get(5)); len(f) >= 4 {
		t, _ := strconv.ParseUint(f[1], 10, 64)
		u, _ := strconv.ParseUint(f[2], 10, 64)
		p.DiskTotal, p.DiskUsed = t*1024, u*1024
	}
	sc = bufio.NewScanner(strings.NewReader(get(6)))
	for sc.Scan() {
		line := sc.Text()
		i := strings.IndexByte(line, ':')
		if i < 0 {
			continue
		}
		if strings.TrimSpace(line[:i]) == "lo" {
			continue
		}
		f := strings.Fields(line[i+1:])
		if len(f) >= 9 {
			rx, _ := strconv.ParseUint(f[0], 10, 64)
			tx, _ := strconv.ParseUint(f[8], 10, 64)
			p.RxTotal += rx
			p.TxTotal += tx
		}
	}
	if f := strings.Fields(get(7)); len(f) >= 1 {
		p.Uptime, _ = strconv.ParseFloat(f[0], 64)
	}
	return p
}

// Bytes formats a byte count: 1.2 GB.
func Bytes(n float64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for n >= 1024 && i < len(units)-1 {
		n /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f %s", n, units[i])
	}
	return fmt.Sprintf("%.1f %s", n, units[i])
}
