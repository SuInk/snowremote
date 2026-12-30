package tailnet

import (
	"context"
	"maps"
	"net"
	"net/netip"
	"strings"
	"time"

	"tailscale.com/ipn/ipnstate"
	"tailscale.com/net/tsaddr"
)

// IsNodeIPv4 is a possible IPv4 node address, never an identity check. Exclude
// Tailscale's service addresses as well as ChromeOS's reserved range.
func IsNodeIPv4(ip netip.Addr) bool {
	return tsaddr.IsTailscaleIPv4(ip) && !reservedInfra.Contains(ip) && !reservedServices.Contains(ip) && ip != exampleIP
}

var (
	reservedInfra    = netip.MustParsePrefix("100.100.0.0/24")
	reservedServices = netip.MustParsePrefix("100.100.100.0/24")
	exampleIP        = netip.MustParseAddr("100.101.102.103")
)

// Only advertise to the same user's online, untagged phones. In particular,
// sharing a tailnet with the user doesn't subscribe an organization to beacons.
func phoneTargets(st *ipnstate.Status) (netip.Addr, []netip.Addr) {
	if st == nil || st.BackendState != "Running" || st.Self == nil || st.Self.UserID == 0 || st.Self.IsTagged() {
		return netip.Addr{}, nil
	}
	var src netip.Addr
	for _, ip := range st.TailscaleIPs {
		if IsNodeIPv4(ip) {
			src = ip
			break
		}
	}
	if !src.IsValid() {
		return src, nil
	}
	var targets []netip.Addr
	for _, p := range st.Peer {
		if p == nil || !p.Online || p.UserID != st.Self.UserID || p.AltSharerUserID != 0 || p.IsTagged() {
			continue
		}
		switch strings.ToLower(p.OS) {
		case "ios", "ipados", "android":
		default:
			continue
		}
		for _, ip := range p.TailscaleIPs {
			if ip != src && IsNodeIPv4(ip) {
				targets = append(targets, ip)
				break
			}
		}
	}
	return src, targets
}

type statusReader interface {
	Status(context.Context) (*ipnstate.Status, error)
}

const (
	phoneBurstInterval = 3 * time.Second
	phoneBurstDuration = 30 * time.Second
	tickerSlack        = 100 * time.Millisecond
	PhoneIdleInterval  = time.Minute
)

type phoneTiming struct {
	started time.Time
	next    time.Time
}

// One schedule per interface, scoped to the lifetime of the advertiser.
// A failed status read is not an offline transition.
type phoneSchedule struct {
	src    netip.Addr
	online map[netip.Addr]phoneTiming
}

func (s *phoneSchedule) due(now time.Time, src netip.Addr, targets []netip.Addr, skip func(netip.Addr) bool) []netip.Addr {
	if src != s.src || s.online == nil {
		s.src, s.online = src, make(map[netip.Addr]phoneTiming)
	}
	seen := make(map[netip.Addr]bool, len(targets))
	var due []netip.Addr
	for _, dst := range targets {
		seen[dst] = true
		t := s.online[dst]
		// Allow a little jitter between ticker timestamps.
		if t.next.Sub(now) > tickerSlack {
			continue
		}
		if skip != nil && skip(dst) {
			// Check again after revocation without waiting for a new online event.
			delete(s.online, dst)
			continue
		}
		if t.started.IsZero() {
			t.started = now
		}
		interval := phoneBurstInterval
		if now.Sub(t.started) >= phoneBurstDuration-tickerSlack {
			interval = PhoneIdleInterval
		}
		// Stay on the ticker's timeline even if a status query took a little longer.
		t.next = now.Add(interval)
		s.online[dst] = t
		due = append(due, dst)
	}
	maps.DeleteFunc(s.online, func(ip netip.Addr, _ phoneTiming) bool { return !seen[ip] })
	return due
}

// NotifyPhones sends on the network that returned the peer list. Don't fall
// back to a different network when an interface disappears.
func NotifyPhones(ctx context.Context, port uint16, notice []byte, system bool, skip func(netip.Addr) bool) {
	var osVPN, embedded phoneSchedule
	ticker := time.NewTicker(phoneBurstInterval)
	defer ticker.Stop()
	for now := time.Now(); ctx.Err() == nil; {
		if system {
			osVPN.notifyVia(ctx, now, systemClient, net.ListenPacket, port, notice, skip)
		}
		n.mu.Lock()
		srv := n.srv
		running := n.status.State == StateRunning
		n.mu.Unlock()
		if srv != nil && running {
			if lc, err := srv.LocalClient(); err == nil {
				embedded.notifyVia(ctx, now, lc, srv.ListenPacket, port, notice, skip)
			}
		} else {
			embedded = phoneSchedule{}
		}
		select {
		case <-ctx.Done():
			return
		case now = <-ticker.C:
		}
	}
}

func (s *phoneSchedule) notifyVia(ctx context.Context, now time.Time, lc statusReader, listen func(string, string) (net.PacketConn, error), port uint16, notice []byte, skip func(netip.Addr) bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	st, err := lc.Status(ctx)
	if err != nil || st == nil {
		return
	}
	src, targets := phoneTargets(st)
	targets = s.due(now, src, targets, skip)
	if len(targets) == 0 || ctx.Err() != nil {
		return
	}
	conn, err := listen("udp4", netip.AddrPortFrom(src, 0).String())
	if err != nil {
		return
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetWriteDeadline(deadline)
	for _, dst := range targets {
		if ctx.Err() != nil {
			return
		}
		_, _ = conn.WriteTo(notice, net.UDPAddrFromAddrPort(netip.AddrPortFrom(dst, port)))
	}
}
