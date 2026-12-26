package transport

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"

	"anyremote/internal/protocol"
)

// NAT is how the routers between here and the internet number what goes out (RFC 4787), as far as
// it matters for a direct connection.
type NAT string

const (
	NATUnknown NAT = ""            // fewer than two STUN servers answered
	NATOpen    NAT = "open"        // a public address of its own
	NATSame    NAT = "independent" // one public port whomever it talks to: others can be told it
	NATVaries  NAT = "dependent"   // another public port for everyone it talks to ("symmetric")
	NATBlocked NAT = "blocked"     // no STUN server answers: UDP doesn't get out
)

// easy says whether the port others are told is the port they reach.
func (n NAT) easy() bool { return n == NATOpen || n == NATSame }

const (
	natWait    = 1500 * time.Millisecond
	natResend  = 400 * time.Millisecond
	natKeep    = 5 * time.Minute
	natTargets = 2 // addresses of each server asked
	natLocals  = 3 // addresses here looked at
)

// natSeen is what a look from one address of this device found.
type natSeen struct {
	kind  NAT
	local netip.Addr
	ports []uint16 // the public ports, in the order they were seen
}

// natCache keeps the kind of the network this device is on for a while.
type natCache struct {
	mu   sync.Mutex
	on   string // the addresses it was found with
	at   time.Time
	seen natSeen
}

var nats natCache

func (c *natCache) look(ctx context.Context, n transport.Net, servers []protocol.ICEServer) natSeen {
	locals := localIPv4(n)
	on := ""
	for _, l := range locals {
		on += l.String() + " "
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if on == c.on && time.Since(c.at) < natKeep && c.seen.kind != NATUnknown && c.seen.kind != NATBlocked {
		return c.seen
	}
	seen := lookNAT(ctx, n, locals, servers)
	if ctx.Err() == nil {
		c.on, c.at, c.seen = on, time.Now(), seen
	}
	return seen
}

// localIPv4 are this device's addresses ICE uses.
func localIPv4(n transport.Net) (out []netip.Addr) {
	ifs, err := n.Interfaces()
	if err != nil {
		return nil
	}
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 || !isPhysicalICEInterface(ifc.Name) {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			p, ok := a.(*net.IPNet)
			if !ok || !isLocalICEIP(p.IP) {
				continue
			}
			if ip, ok := netip.AddrFromSlice(p.IP); ok && ip.Unmap().Is4() && len(out) < natLocals {
				out = append(out, ip.Unmap())
			}
		}
	}
	return out
}

// lookNAT asks several STUN servers from one socket each: do they all see the same port? With
// several networks (Wi-Fi and cellular) the one easiest to reach counts, as ICE tries them all.
func lookNAT(ctx context.Context, n transport.Net, locals []netip.Addr, servers []protocol.ICEServer) natSeen {
	to := stunAddrs(ctx, n, servers)
	found := make([]natSeen, len(locals))
	var wg sync.WaitGroup
	for i, l := range locals {
		wg.Add(1)
		go func() {
			defer wg.Done()
			found[i] = lookNATFrom(ctx, n, l, to)
		}()
	}
	wg.Wait()
	order := []NAT{NATOpen, NATSame, NATVaries, NATUnknown, NATBlocked}
	best := natSeen{kind: NATUnknown} // IPv6 only, say
	for i, f := range found {
		if i == 0 || slices.Index(order, f.kind) < slices.Index(order, best.kind) {
			best = f
		}
	}
	return best
}

func stunAddrs(ctx context.Context, n transport.Net, servers []protocol.ICEServer) []netip.AddrPort {
	var hosts []string
	for _, s := range servers {
		for _, u := range s.URLs {
			h, ok := strings.CutPrefix(strings.ToLower(u), "stun:")
			if !ok {
				continue
			}
			if _, _, err := net.SplitHostPort(h); err != nil {
				h = net.JoinHostPort(strings.Trim(h, "[]"), "3478")
			}
			if !slices.Contains(hosts, h) {
				hosts = append(hosts, h)
			}
		}
	}
	found := make([][]netip.AddrPort, len(hosts))
	ctx, cancel := context.WithTimeout(ctx, natWait)
	defer cancel()
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name, port, _ := net.SplitHostPort(h)
			p, err := net.LookupPort("udp", port)
			if err != nil {
				return
			}
			var ips []netip.Addr
			if ip, err := netip.ParseAddr(name); err == nil {
				ips = []netip.Addr{ip}
			} else {
				ips, _ = net.DefaultResolver.LookupNetIP(ctx, "ip4", name)
			}
			for _, ip := range ips {
				// A proxy's made-up address leads nowhere from a physical interface.
				if ip = ip.Unmap(); ip.Is4() && !proxyPrefix.Contains(ip) && len(found[i]) < natTargets {
					found[i] = append(found[i], netip.AddrPortFrom(ip, uint16(p)))
				}
			}
			if len(found[i]) == 0 { // the network ICE uses may know better than a proxy's DNS
				if u, err := n.ResolveUDPAddr("udp4", h); err == nil {
					if a := unmapped(u.AddrPort()); a.Addr().Is4() && !proxyPrefix.Contains(a.Addr()) {
						found[i] = append(found[i], a)
					}
				}
			}
		}()
	}
	wg.Wait()
	var out []netip.AddrPort
	for _, f := range found {
		out = append(out, f...)
	}
	return out
}

func lookNATFrom(ctx context.Context, n transport.Net, local netip.Addr, to []netip.AddrPort) natSeen {
	seen := natSeen{kind: NATBlocked, local: local}
	if len(to) == 0 {
		seen.kind = NATUnknown
		return seen
	}
	conn, err := n.ListenUDP("udp4", &net.UDPAddr{IP: local.AsSlice()})
	if err != nil {
		seen.kind = NATUnknown
		return seen
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	asked := map[[stun.TransactionIDSize]byte]netip.AddrPort{}
	msgs := make([]*stun.Message, len(to))
	for i, a := range to {
		m, err := stun.Build(stun.TransactionID, stun.BindingRequest)
		if err != nil {
			return seen
		}
		msgs[i], asked[m.TransactionID] = m, a
	}
	answers := map[netip.Addr]netip.AddrPort{} // by server
	// Two that saw different ports settle it, and so do three that saw the same.
	settled := func() bool {
		var one netip.AddrPort
		for _, a := range answers {
			if one.IsValid() && a != one {
				return true
			}
			one = a
		}
		return len(asked) == 0 || len(answers) >= 3
	}
	buf := make([]byte, 1500)
	for end := time.Now().Add(natWait); time.Now().Before(end) && !settled(); {
		for i, a := range to {
			if _, waiting := asked[msgs[i].TransactionID]; waiting {
				_, _ = conn.WriteTo(msgs[i].Raw, net.UDPAddrFromAddrPort(a))
			}
		}
		again := time.Now().Add(natResend)
		if again.After(end) {
			again = end
		}
		_ = conn.SetReadDeadline(again)
		for !settled() {
			k, _, err := conn.ReadFrom(buf)
			if err != nil {
				break
			}
			r := &stun.Message{Raw: append([]byte(nil), buf[:k]...)}
			if r.Decode() != nil || r.Type != stun.BindingSuccess {
				continue
			}
			server, ok := asked[r.TransactionID]
			var x stun.XORMappedAddress
			if !ok || x.GetFrom(r) != nil {
				continue
			}
			ip, ok := netip.AddrFromSlice(x.IP)
			if !ok {
				continue
			}
			delete(asked, r.TransactionID)
			answers[server.Addr()] = netip.AddrPortFrom(ip.Unmap(), uint16(x.Port))
			seen.ports = append(seen.ports, uint16(x.Port))
		}
		if ctx.Err() != nil {
			break
		}
	}
	var first netip.AddrPort
	same := true
	for _, a := range answers {
		if !first.IsValid() {
			first = a
		}
		same = same && a == first
	}
	switch {
	case len(answers) == 0:
	case first.Addr() == local:
		seen.kind = NATOpen
	case !same:
		seen.kind = NATVaries
	case len(answers) >= 2:
		seen.kind = NATSame
	default:
		seen.kind = NATUnknown
	}
	return seen
}
