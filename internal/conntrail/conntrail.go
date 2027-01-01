// Package conntrail keeps a bounded connection history for optional feedback diagnostics.
package conntrail

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"anyremote/internal/clientconn"
	"anyremote/internal/securechan"
	"anyremote/internal/tailnet"
	"anyremote/internal/transport"
	"anyremote/internal/wgnet"
)

// keep is how many steps are kept: the first few and the newest. Trying again goes on for hours.
const (
	keepFirst = 3
	keep      = 12
)

// apart is how long after the last step a try starts a new trail: it is another time the person sat down to it.
const apart = time.Minute

// Trail is safe for use by several goroutines. The zero value is ready.
type Trail struct {
	mu       sync.Mutex
	key      string // the computer it is about
	since    time.Time
	until    time.Time // when it connected; zero while it hasn't
	last     time.Time // of the newest step
	tries    int
	steps    []step
	left     int // steps left out after the first ones
	versions map[string]string
	direct   *transport.DirectReport // of the last connection to it
}

type step struct {
	attempt    int
	elapsed    time.Duration
	candidates int
	way        string // of route, or "" for looking for one
	ways       []string
	took       time.Duration
	result     string // a word of result, translated when shown
	detail     string
	why        string // why a connection that was up dropped
}

// Begin starts a try at the computer key names (its ID, or its addresses). Tries at the same one
// follow each other until it connects.
func (t *Trail) Begin(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if key != t.key || t.since.IsZero() || !t.until.IsZero() || time.Since(t.last) > apart {
		t.reset(key)
	}
	t.last = time.Now()
	t.tries++
}

func (t *Trail) reset(key string) {
	if key != t.key {
		t.direct = nil
	}
	t.key, t.since, t.until, t.last, t.tries, t.steps, t.left = key, time.Now(), time.Time{}, time.Now(), 0, nil, 0
}

func (t *Trail) add(s step) {
	t.last = time.Now()
	s.attempt, s.elapsed = t.tries, t.last.Sub(t.since)
	t.steps = append(t.steps, s)
	if len(t.steps) > keep {
		t.steps = slices.Delete(t.steps, keepFirst, keepFirst+1)
		t.left++
	}
}

// NoAnswer records that none of the addresses answered in a quick look. A lone one is tried right
// after, and says more.
func (t *Trail) NoAnswer(cands []string, took time.Duration) {
	if len(cands) < 2 {
		return
	}
	var ways []string
	for _, c := range cands {
		if w := route(c); !slices.Contains(ways, w) {
			ways = append(ways, w)
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.add(step{candidates: len(cands), ways: ways, took: took, result: "没有回应"})
}

// Tried records a try at endpoint that failed with err.
func (t *Trail) Tried(endpoint string, took time.Duration, err error) {
	r, detail := result(err)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.add(step{way: route(endpoint), took: took, result: r, detail: detail})
}

// Connected ends it: hostID runs this version of SnowRemote ("" when it doesn't say).
func (t *Trail) Connected(endpoint, hostID, version string, took time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.add(step{way: route(endpoint), took: took, result: "连上了"})
	t.until = time.Now()
	t.key = hostID
	t.saw(hostID, version)
}

// Saw notes the version the computer runs, for a later try that doesn't get as far as asking.
func (t *Trail) Saw(hostID, version string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.saw(hostID, version)
}

func (t *Trail) saw(hostID, version string) {
	if hostID == "" || version == "" {
		return
	}
	if t.versions == nil {
		t.versions = map[string]string{}
	}
	t.versions[hostID] = version
}

// Lost starts over with a connection that was up, at endpoint, and dropped.
func (t *Trail) Lost(hostID, endpoint string, err error) {
	r, detail := result(err)
	t.mu.Lock()
	defer t.mu.Unlock()
	up := time.Duration(0)
	if !t.until.IsZero() {
		up = time.Since(t.until)
	}
	t.reset(hostID)
	t.add(step{way: route(endpoint), took: up, result: "用着的时候断开", why: r, detail: detail})
}

// Waiting is how long it has been trying, 0 once connected or before the first try.
func (t *Trail) Waiting() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.since.IsZero() || !t.until.IsZero() {
		return 0
	}
	return time.Since(t.since)
}

// Report is the trail in plain lines, in the language of tr; "" when nothing was tried. tailscale is
// whether this device's own Tailscale runs.
func (t *Trail) Report(tr func(string) string, tailscale bool) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.since.IsZero() {
		return ""
	}
	var b strings.Builder
	end := t.until
	if end.IsZero() {
		fmt.Fprintf(&b, tr("还没连上，从开始到现在 %s，试了 %d 次"), seconds(tr, time.Since(t.since)), t.tries)
	} else {
		fmt.Fprintf(&b, tr("连上了，用了 %s，试了 %d 次"), seconds(tr, end.Sub(t.since)), t.tries)
	}
	on := tr("没开")
	if tailscale {
		on = tr("开着")
	}
	b.WriteString("\n" + fmt.Sprintf(tr("这台设备的 Tailscale：%s"), on))
	if v := t.versions[t.key]; v != "" {
		b.WriteString("\n" + fmt.Sprintf(tr("电脑上的 SnowRemote：%s"), v))
	}
	if d := t.direct; d != nil {
		way := tr("还在试")
		switch {
		case d.Up:
			way = tr("成功")
		case d.Failed:
			way = tr("没成功")
		}
		line := []string{way}
		if d.Known {
			line = append(line, fmt.Sprintf(tr("这台设备的网络%s"), tr(networks[d.Here])))
		}
		if d.Told {
			line = append(line, fmt.Sprintf(tr("电脑的网络%s"), tr(networks[d.There])))
		}
		b.WriteString("\n" + fmt.Sprintf(tr("画面直连：%s"), strings.Join(line, " · ")))
	}
	for i, s := range t.steps {
		if i == keepFirst && t.left > 0 {
			b.WriteString("\n" + fmt.Sprintf(tr("…中间 %d 步略去"), t.left))
		}
		way := tr(s.way)
		if s.way == "" {
			ways := make([]string, len(s.ways))
			for i, w := range s.ways {
				ways[i] = tr(w)
			}
			way = strings.Join(ways, " + ")
		}
		line := []string{way, seconds(tr, s.took), tr(s.result)}
		if s.why != "" && s.why != "连接断开" {
			line = append(line, tr(s.why))
		}
		if s.detail != "" {
			line = append(line, s.detail)
		}
		line = append(line, fmt.Sprintf("try=%d +%dms duration=%dms", s.attempt, s.elapsed.Milliseconds(), s.took.Milliseconds()))
		if s.candidates > 0 {
			line = append(line, fmt.Sprintf("candidates=%d", s.candidates))
		}
		b.WriteString("\n- " + strings.Join(line, " · "))
	}
	return b.String()
}

// Direct records how the direct way of the connection that is up goes.
func (t *Trail) Direct(r transport.DirectReport) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.direct = &r
}

// networks says how hard each kind of network is to get through.
var networks = map[transport.NAT]string{
	transport.NATOpen:    "有公网地址",
	transport.NATSame:    "容易直连",
	transport.NATVaries:  "很难直连（对称 NAT）",
	transport.NATBlocked: "不通 UDP",
	transport.NATUnknown: "看不出类型",
}

func seconds(tr func(string) string, d time.Duration) string {
	if d >= 2*time.Minute {
		return fmt.Sprintf(tr("%d 分钟"), int(d.Minutes()))
	}
	return fmt.Sprintf(tr("%.1f 秒"), d.Seconds())
}

// route is the kind of way endpoint is, never the address.
func route(endpoint string) string {
	switch {
	case strings.Contains(endpoint, "/r/"):
		return "中继"
	case strings.Contains(endpoint, "/f/"):
		return "转发"
	}
	host := endpoint
	if u, err := url.Parse(endpoint); err == nil && u.Host != "" {
		host = u.Host
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip, err := netip.ParseAddr(host)
	switch {
	case wgnet.Usable(endpoint):
		return "WireGuard"
	case tailnet.Usable(endpoint), strings.HasSuffix(host, ".ts.net"), err == nil && tailscaleNet(ip):
		return "Tailscale"
	case err == nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()), strings.HasSuffix(strings.TrimSuffix(host, "."), ".local"):
		return "局域网"
	}
	return "其他地址"
}

var (
	tailscale4 = netip.MustParsePrefix("100.64.0.0/10")
	tailscale6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

func tailscaleNet(ip netip.Addr) bool { return tailscale4.Contains(ip) || tailscale6.Contains(ip) }

// result is what came of a try, and for an error of no known kind its own words without any address.
func result(err error) (word, detail string) {
	var denied *clientconn.ErrPairingDenied
	var ne net.Error
	if err == nil {
		return "连接断开", ""
	}
	msg := err.Error()
	switch {
	case errors.As(err, &denied):
		return "电脑没有允许", ""
	case errors.Is(err, clientconn.ErrPINRequired):
		return "电脑没让这台设备连", ""
	case errors.Is(err, securechan.ErrHostIDMismatch):
		return "回应的是另一台电脑", ""
	case errors.Is(err, clientconn.ErrSelfConnect):
		return "是这台设备自己", ""
	case errors.Is(err, context.Canceled):
		return "取消了", ""
	case errors.Is(err, syscall.ECONNREFUSED), strings.Contains(msg, "connection refused"):
		return "地址通，但 SnowRemote 没在运行", ""
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH), strings.Contains(msg, "no route to host"), strings.Contains(msg, "network is unreachable"), strings.Contains(msg, "host is down"):
		return "网络到不了那里", ""
	case errors.As(err, &ne) && ne.Timeout(), errors.Is(err, context.DeadlineExceeded), strings.Contains(msg, "i/o timeout"), strings.Contains(msg, "deadline exceeded"):
		return "没有回应", ""
	case errors.Is(err, syscall.ECONNRESET), strings.Contains(msg, "connection reset"), strings.Contains(msg, "websocket: close 1006"):
		return "连接断开", ""
	}
	return "出错", scrub(msg)
}

var private = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://\S+`),                      // an address on the web
	regexp.MustCompile(`\S+@\S+`),                                            // an email
	regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}(:\d+)?\b`),                   // IPv4
	regexp.MustCompile(`\[?(?i:[0-9a-f]{0,4}:){2,}[0-9a-f.%a-z]*\]?(:\d+)?`), // IPv6
	regexp.MustCompile(`(?i)\b([a-z0-9_-]+\.)+[a-z][a-z0-9-]+\.?(:\d+)?`),    // a host's name
	regexp.MustCompile(`(?i)\b[0-9a-f]{12,}\b`),                              // an ID or key
	regexp.MustCompile(`(["“'‘「]).*?(["”'’」])`),                              // what was quoted: a name, a path
	regexp.MustCompile(`(^|\s)[~/]\S*/\S*`),                                  // a file's path
}

// scrub leaves out of an error's words what tells whose it is.
func scrub(msg string) string {
	for _, re := range private {
		msg = re.ReplaceAllString(msg, " … ")
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if r := []rune(msg); len(r) > 160 {
		msg = string(r[:160]) + "…"
	}
	return msg
}

// Backdate makes the trail begin that much earlier, for tests of what a long wait shows.
func (t *Trail) Backdate(d time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.since = t.since.Add(-d)
}
