package clientconn

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"anyremote/internal/devicegroup"
	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
	"anyremote/internal/tailnet"
	"anyremote/internal/wgnet"
)

const (
	// overlayHeadStart gives LAN addresses a brief Happy-Eyeballs head start before waking
	// Tailscale/WireGuard; if all LAN addresses fail sooner (e.g. ENETUNREACH on cellular),
	// overlay dialing starts immediately without waiting.
	overlayHeadStart   = 120 * time.Millisecond
	lanRaceTimeout     = 1500 * time.Millisecond
	overlayRaceTimeout = 10 * time.Second
	tailnetWaitTimeout = 20 * time.Second

	lanAnswer  = 4 * time.Second // a computer on the local network answers in far less, a lost packet or two included
	lanUpgrade = 6 * time.Second // … and SnowRemote on it, once it took the connection
	secondTry  = 4 * time.Second // more for an address that had all of overlayRaceTimeout just now
)

// Patience is how long Connect should wait for ep (ConnectOptions.DialTimeout and TCPTimeout; 0 is the
// usual). A computer that is off, or whose firewall drops what comes, never answers: the person waits
// that long to be told. raced says RaceEndpoints tried ep and others just now, connected that ep won.
// Tailscale keeps the time its first packets take through a relay far away.
func Patience(ep string, raced, connected bool) (dial, tcp time.Duration) {
	addr, ok := DialAddr(ep)
	if !ok {
		return 0, 0
	}
	host, _, _ := net.SplitHostPort(addr)
	ip, err := netip.ParseAddr(host)
	local := err == nil && (ip.Unmap().IsPrivate() || ip.IsLinkLocalUnicast()) && !tailnet.IsTailnetHost(host)
	switch overlay := isOverlayAddr(addr); {
	case connected && local && !overlay:
		return lanUpgrade, 0
	case connected:
		return 0, 0
	case overlay && raced:
		return 0, secondTry
	case overlay, tailnet.IsTailnetHost(host):
		return 0, overlayRaceTimeout
	case local:
		return 0, lanAnswer
	}
	return 0, 0
}

// DialAddr extracts the TCP host:port that normalizeClientWSURL will dial for raw.
func DialAddr(raw string) (string, bool) {
	if devicegroup.Target(raw) != "" {
		return "", false
	}
	_, wsURL := normalizeClientWSURL(raw)
	u, err := url.Parse(wsURL)
	if err != nil || u.Host == "" {
		return "", false
	}
	if u.Port() == "" {
		if u.Scheme == "wss" {
			return net.JoinHostPort(u.Hostname(), "443"), true
		}
		return net.JoinHostPort(u.Hostname(), strconv.Itoa(protocol.DefaultPort)), true
	}
	return u.Host, true
}

func isOverlayAddr(addr string) bool {
	if wgnet.Usable(addr) || tailnet.Usable(addr) {
		return true
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	st := tailnet.Current().State
	return tailnet.IsTailnetHost(host) && (st == tailnet.StateStarting || st == tailnet.StateRunning)
}

func needsTailnetWait(addr string) bool {
	if tailnet.Running() || wgnet.Usable(addr) {
		return false
	}
	if tailnet.Current().State != tailnet.StateStarting {
		return false
	}
	host, _, err := net.SplitHostPort(addr)
	return err == nil && tailnet.IsTailnetHost(host)
}

// DedupeEndpoints trims and deduplicates candidate endpoints while preserving order.
func DedupeEndpoints(cands []string) []string {
	seen := make(map[string]bool, len(cands))
	out := make([]string, 0, len(cands))
	for _, ep := range cands {
		ep = strings.TrimSpace(ep)
		if ep != "" && !seen[ep] {
			seen[ep] = true
			out = append(out, ep)
		}
	}
	return out
}

// ResumeEndpoints also tries the current default for a saved 0.2.23
// address. Only do this for a reconnect pinned to the original computer.
// Older hosts and explicit ports keep their original candidates.
func ResumeEndpoints(routes []string, hostID string, group *devicegroup.Client) []string {
	if !securechan.IsHostID(hostID) {
		return routes
	}
	if group != nil {
		routes = group.WithRelay(routes, hostID)
	}
	for _, ep := range routes {
		if devicegroup.Target(ep) != "" || strings.Contains(ep, "://") {
			continue
		}
		host, port, err := net.SplitHostPort(ep)
		if err == nil && host != "" && port == "7890" {
			routes = append(routes, net.JoinHostPort(host, strconv.Itoa(protocol.DefaultPort)))
		}
	}
	return DedupeEndpoints(routes)
}

// RaceEndpoints dials candidate endpoints with Happy-Eyeballs staggering and returns the first
// live TCP connection so Connect can upgrade it to WebSocket directly without re-dialing TCP.
// When only one candidate is given (or all probes fail), conn is nil and winnerEP is the best
// endpoint for Connect to try with its full handshake timeout.
func RaceEndpoints(ctx context.Context, rawCands []string) (winnerEP string, conn net.Conn, viaTailnet bool) {
	return RacePreferred(ctx, rawCands, "")
}

// RacePreferred gives a previous direct winner a short lead among addresses
// of the same class. A remembered tailnet never holds up a local connection.
func RacePreferred(ctx context.Context, rawCands []string, preferred string) (winnerEP string, conn net.Conn, viaTailnet bool) {
	cands := DedupeEndpoints(rawCands)
	if len(cands) == 0 {
		return "", nil, false
	}
	if len(cands) == 1 {
		addr, ok := DialAddr(cands[0])
		if ok && needsTailnetWait(addr) {
			wctx, cancel := context.WithTimeout(ctx, tailnetWaitTimeout)
			tailnet.WaitRunning(wctx)
			cancel()
		}
		return cands[0], nil, false
	}

	type candInfo struct {
		ep      string
		addr    string
		overlay bool
	}
	// The system VPN has no in-process node. A preferred Tailscale route
	// should lead old VPN addresses without holding up LAN candidates.
	preferredHost, _, _ := net.SplitHostPort(preferred)
	preferVPN := tailnet.IsTailnetHost(preferredHost)
	items := make([]candInfo, 0, len(cands))
	localCount := 0
	var first *candInfo
	for _, ep := range cands {
		addr, ok := DialAddr(ep)
		if !ok {
			continue
		}
		ov := isOverlayAddr(addr)
		if preferVPN {
			host, _, _ := net.SplitHostPort(addr)
			ov = ov || tailnet.IsTailnetHost(host)
		}
		if !ov {
			localCount++
		}
		item := candInfo{ep: ep, addr: addr, overlay: ov}
		if ep == preferred {
			first = &item
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		return cands[0], nil, false
	}

	raceCtx, cancelRace := context.WithCancel(ctx)
	defer cancelRace()

	lanDone := make(chan struct{})
	var lanRem atomic.Int32
	if localCount == 0 {
		close(lanDone)
	} else {
		lanRem.Store(int32(localCount))
	}

	type dialWin struct {
		ep         string
		conn       net.Conn
		viaTailnet bool
	}
	resCh := make(chan dialWin, len(items))
	var claimed atomic.Bool
	preferredDone := make(chan struct{})

	for _, it := range items {
		go func(it candInfo) {
			if it.overlay && localCount > 0 {
				timer := time.NewTimer(overlayHeadStart)
				select {
				case <-raceCtx.Done():
					timer.Stop()
					resCh <- dialWin{}
					return
				case <-lanDone:
					timer.Stop()
				case <-timer.C:
				}
			}
			if first != nil && first.overlay == it.overlay {
				if first.ep == it.ep {
					defer close(preferredDone)
				} else {
					timer := time.NewTimer(50 * time.Millisecond)
					select {
					case <-raceCtx.Done():
						timer.Stop()
						resCh <- dialWin{}
						return
					case <-preferredDone:
						timer.Stop()
					case <-timer.C:
					}
				}
			}
			if needsTailnetWait(it.addr) {
				wctx, wcancel := context.WithTimeout(raceCtx, tailnetWaitTimeout)
				tailnet.WaitRunning(wctx)
				wcancel()
				if raceCtx.Err() != nil {
					resCh <- dialWin{}
					return
				}
			}

			timeout := lanRaceTimeout
			if it.overlay {
				timeout = overlayRaceTimeout
			}
			dctx, dcancel := context.WithTimeout(raceCtx, timeout)
			c, viaNode, err := tailnet.Dial(dctx, "tcp", it.addr)
			dcancel()
			if err != nil {
				if !it.overlay && localCount > 0 && lanRem.Add(-1) == 0 {
					close(lanDone)
				}
				resCh <- dialWin{}
				return
			}
			if claimed.CompareAndSwap(false, true) {
				cancelRace()
				resCh <- dialWin{ep: it.ep, conn: c, viaTailnet: viaNode}
				return
			}
			_ = c.Close()
			resCh <- dialWin{}
		}(it)
	}

	for range items {
		if w := <-resCh; w.conn != nil {
			return w.ep, w.conn, w.viaTailnet
		}
	}

	for _, ep := range cands {
		if devicegroup.Target(ep) != "" {
			return ep, nil, false
		}
	}
	// None answered the quick race: fall back to an overlay address first (which may need the full
	// handshake timeout over a distant DERP relay), otherwise the first candidate.
	for _, it := range items {
		if it.overlay {
			return it.ep, nil, false
		}
	}
	return moreTime(cands), nil, false
}

// moreTime is the address to go on with when none answered and this app's own networks reach none: one of
// the Tailscale app's. Away from home the local ones can't answer, and lanRaceTimeout is short for a
// first packet that goes through a relay far away.
func moreTime(cands []string) string {
	for _, ep := range cands {
		if addr, ok := DialAddr(ep); ok {
			if host, _, err := net.SplitHostPort(addr); err == nil && tailnet.IsTailnetHost(host) {
				return ep
			}
		}
	}
	return cands[0]
}
