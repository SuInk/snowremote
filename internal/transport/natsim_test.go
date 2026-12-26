package transport

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"
)

// A small internet in memory: computers behind routers that number what goes out in different ways
// (RFC 4787), and STUN servers. pion's own (transport/vnet) has neither ports opened by request, nor
// routers behind routers that count up, nor IPv6 behind a firewall.

type simInternet struct {
	delay time.Duration
	mu    sync.Mutex
	at    map[netip.Addr]simNode // public addresses
	stuns map[netip.AddrPort]bool
}

// simNode takes a packet from the internet's side.
type simNode interface {
	inbound(from, to netip.AddrPort, b []byte)
}

func newSimInternet(delay time.Duration) *simInternet {
	return &simInternet{delay: delay, at: map[netip.Addr]simNode{}, stuns: map[netip.AddrPort]bool{}}
}

func (w *simInternet) stun(addrs ...string) *simInternet {
	for _, a := range addrs {
		w.stuns[netip.MustParseAddrPort(a)] = true
	}
	return w
}

func (w *simInternet) send(from, to netip.AddrPort, b []byte) {
	time.AfterFunc(w.delay, func() {
		w.mu.Lock()
		node, isSTUN := w.at[to.Addr()], w.stuns[to]
		w.mu.Unlock()
		if isSTUN {
			m := &stun.Message{Raw: append([]byte(nil), b...)}
			if m.Decode() != nil || m.Type != stun.BindingRequest {
				return
			}
			r, err := stun.Build(stun.NewTransactionIDSetter(m.TransactionID), stun.BindingSuccess,
				&stun.XORMappedAddress{IP: from.Addr().AsSlice(), Port: int(from.Port())}, stun.Fingerprint)
			if err == nil {
				w.send(to, from, r.Raw)
			}
			return
		}
		if node != nil {
			node.inbound(from, to, b)
		}
	})
}

type simKind struct {
	varies bool                             // another port for every destination
	open   bool                             // lets everyone in to a port in use
	noUDP  bool                             // nothing gets out
	flood  int                              // more new connections than this in a second cut it off for a while; 0: none do
	port   func(n int, r *rand.Rand) uint16 // the port of the n-th mapping; nil: any
}

// simRouter is a NAT. Its outside is the internet or another router.
type simRouter struct {
	kind    simKind
	public  netip.Addr
	up      func(from, to netip.AddrPort, b []byte)
	mu      sync.Mutex
	rnd     *rand.Rand
	n       int
	out     map[[2]netip.AddrPort]uint16 // inside socket (and destination) to port
	in      map[uint16]netip.AddrPort
	allowed map[uint16]map[netip.AddrPort]bool
	opened  map[uint16]netip.AddrPort // by request (UPnP)
	inside  map[netip.Addr]simNode
	sent    int
	recent  []time.Time // new connections in the last second
	cut     time.Time   // until when nothing passes
}

func (w *simInternet) router(public string, k simKind, behind *simRouter) *simRouter {
	r := &simRouter{kind: k, public: netip.MustParseAddr(public), rnd: rand.New(rand.NewPCG(rand.Uint64(), 1)),
		out: map[[2]netip.AddrPort]uint16{}, in: map[uint16]netip.AddrPort{}, allowed: map[uint16]map[netip.AddrPort]bool{},
		opened: map[uint16]netip.AddrPort{}, inside: map[netip.Addr]simNode{}}
	if behind != nil {
		behind.inside[r.public] = r
		r.up = behind.outbound
	} else {
		w.at[r.public] = r
		r.up = w.send
	}
	return r
}

func (r *simRouter) outbound(from, to netip.AddrPort, b []byte) {
	r.mu.Lock()
	if r.kind.noUDP || time.Now().Before(r.cut) {
		r.mu.Unlock()
		return
	}
	if node := r.inside[to.Addr()]; node != nil { // on the same network
		r.mu.Unlock()
		node.inbound(from, to, b)
		return
	}
	r.sent++
	key := [2]netip.AddrPort{from}
	if r.kind.varies {
		key[1] = to
	}
	p, ok := r.out[key]
	for !ok {
		if r.kind.port != nil {
			p = r.kind.port(r.n, r.rnd)
			r.n++
		} else {
			p = uint16(1024 + r.rnd.IntN(64512))
		}
		_, used := r.in[p]
		_, taken := r.opened[p]
		if ok = !used && !taken; ok {
			r.out[key], r.in[p], r.allowed[p] = p, from, map[netip.AddrPort]bool{}
		}
	}
	if !r.allowed[p][to] && r.kind.flood > 0 {
		now := time.Now()
		r.recent = append(slices.DeleteFunc(r.recent, func(t time.Time) bool { return now.Sub(t) > time.Second }), now)
		if len(r.recent) > r.kind.flood {
			r.cut = now.Add(time.Minute)
		}
	}
	r.allowed[p][to] = true
	r.mu.Unlock()
	r.up(netip.AddrPortFrom(r.public, p), to, b)
}

func (r *simRouter) inbound(from, to netip.AddrPort, b []byte) {
	r.mu.Lock()
	if time.Now().Before(r.cut) {
		r.mu.Unlock()
		return
	}
	inside, ok := r.in[to.Port()]
	ok = ok && (r.kind.open || r.allowed[to.Port()][from])
	if o, opened := r.opened[to.Port()]; opened && !ok {
		// What answers leaves by the same port.
		inside, ok = o, true
		key := [2]netip.AddrPort{o}
		if r.kind.varies {
			key[1] = from
		}
		r.out[key], r.in[to.Port()] = to.Port(), o
		if r.allowed[to.Port()] == nil {
			r.allowed[to.Port()] = map[netip.AddrPort]bool{}
		}
		r.allowed[to.Port()][from] = true
	}
	node := r.inside[inside.Addr()]
	r.mu.Unlock()
	if ok && node != nil {
		node.inbound(from, inside, b)
	}
}

// open is what the router does when it is asked for a port that lets everyone in.
func (r *simRouter) open(local netip.AddrPort) netip.AddrPort {
	r.mu.Lock()
	defer r.mu.Unlock()
	for {
		p := uint16(1024 + r.rnd.IntN(64512))
		if _, used := r.in[p]; !used {
			r.opened[p] = local
			return netip.AddrPortFrom(r.public, p)
		}
	}
}

func (r *simRouter) packets() int { r.mu.Lock(); defer r.mu.Unlock(); return r.sent }

// simHost is a phone or a computer; it is the transport.Net ICE runs on.
type simHost struct {
	transport.Net // nil: the rest isn't used
	w             *simInternet
	router        *simRouter
	v4, v6        netip.Addr
	mu            sync.Mutex
	socks         map[netip.AddrPort]*simConn
	asked6        map[[2]netip.AddrPort]bool // the IPv6 firewall: who was written to from where
	next          uint16
	most          int
	wild          bool // sockets don't say their address, as physNet's through a tunnel
}

func (w *simInternet) host(r *simRouter, v4, v6 string) *simHost {
	h := &simHost{w: w, router: r, socks: map[netip.AddrPort]*simConn{}, asked6: map[[2]netip.AddrPort]bool{}, next: 50000}
	if v4 != "" {
		h.v4 = netip.MustParseAddr(v4)
		r.inside[h.v4] = h
	}
	if v6 != "" {
		h.v6 = netip.MustParseAddr(v6)
		w.at[h.v6] = h
	}
	return h
}

func (h *simHost) inbound(from, to netip.AddrPort, b []byte) {
	h.mu.Lock()
	c := h.socks[to]
	if to.Addr().Is6() && !h.asked6[[2]netip.AddrPort{to, from}] {
		c = nil
	}
	h.mu.Unlock()
	if c == nil {
		return
	}
	select {
	case c.got <- simPacket{from, append([]byte(nil), b...)}:
	default:
	}
}

func (h *simHost) Interfaces() ([]*transport.Interface, error) {
	ifc := transport.NewInterface(net.Interface{Index: 1, Name: "en0", MTU: 1500, Flags: net.FlagUp | net.FlagRunning})
	if h.v4.IsValid() {
		ifc.AddAddress(&net.IPNet{IP: h.v4.AsSlice(), Mask: net.CIDRMask(24, 32)})
	}
	if h.v6.IsValid() {
		ifc.AddAddress(&net.IPNet{IP: h.v6.AsSlice(), Mask: net.CIDRMask(64, 128)})
	}
	return []*transport.Interface{ifc}, nil
}

func (h *simHost) ResolveUDPAddr(network, address string) (*net.UDPAddr, error) {
	a, err := net.ResolveUDPAddr("udp", address) // numbers only
	if err == nil && (a.IP.To4() == nil) != (network == "udp6") {
		return nil, errors.New("no such address")
	}
	return a, err
}

func (h *simHost) ListenUDP(_ string, local *net.UDPAddr) (transport.UDPConn, error) {
	ip, ok := netip.AddrFromSlice(local.IP)
	if !ok || ip.Unmap() != h.v4 && ip != h.v6 {
		return nil, fmt.Errorf("can't listen on %v", local)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next++
	c := &simConn{h: h, at: netip.AddrPortFrom(ip.Unmap(), h.next), got: make(chan simPacket, 4096), closed: make(chan struct{}), moved: make(chan struct{})}
	h.socks[c.at] = c
	h.most = max(h.most, len(h.socks))
	return c, nil
}

type simPacket struct {
	from netip.AddrPort
	b    []byte
}

type simConn struct {
	transport.UDPConn // nil: the rest isn't used
	h                 *simHost
	at                netip.AddrPort
	got               chan simPacket
	closed            chan struct{}
	once              sync.Once
	mu                sync.Mutex
	deadline          time.Time
	moved             chan struct{} // closed when the deadline changes
}

func (c *simConn) LocalAddr() net.Addr {
	if c.h.wild && c.at.Addr().Is4() {
		return &net.UDPAddr{IP: net.IPv4zero, Port: int(c.at.Port())}
	}
	return net.UDPAddrFromAddrPort(c.at)
}

func (c *simConn) Close() error {
	c.once.Do(func() {
		close(c.closed)
		c.h.mu.Lock()
		delete(c.h.socks, c.at)
		c.h.mu.Unlock()
	})
	return nil
}

func (c *simConn) SetDeadline(t time.Time) error    { return c.SetReadDeadline(t) }
func (c *simConn) SetWriteDeadline(time.Time) error { return nil }
func (c *simConn) SetReadBuffer(int) error          { return nil }
func (c *simConn) SetWriteBuffer(int) error         { return nil }

func (c *simConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deadline = t
	close(c.moved)
	c.moved = make(chan struct{})
	return nil
}

func (c *simConn) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		c.mu.Lock()
		deadline, moved := c.deadline, c.moved
		c.mu.Unlock()
		ctx, cancel := context.Background(), context.CancelFunc(func() {})
		if !deadline.IsZero() {
			ctx, cancel = context.WithDeadline(ctx, deadline)
		}
		select {
		case <-ctx.Done():
			cancel()
			return 0, nil, context.DeadlineExceeded
		default:
		}
		select {
		case p := <-c.got:
			cancel()
			return copy(b, p.b), net.UDPAddrFromAddrPort(p.from), nil
		case <-c.closed:
			cancel()
			return 0, nil, net.ErrClosed
		case <-ctx.Done():
		case <-moved:
		}
		cancel()
	}
}

func (c *simConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	select {
	case <-c.closed:
		return 0, net.ErrClosed
	default:
	}
	to := unmapped(addr.(*net.UDPAddr).AddrPort())
	b = append([]byte(nil), b...)
	switch {
	case to.Addr() == c.h.v4 || to.Addr() == c.h.v6: // to itself
		c.h.inbound(c.at, to, b)
	case to.Addr().Is4() != c.at.Addr().Is4():
		return 0, errors.New("another kind of address")
	case to.Addr().Is4():
		c.h.router.outbound(c.at, to, b)
	default:
		c.h.mu.Lock()
		c.h.asked6[[2]netip.AddrPort{c.at, to}] = true
		c.h.mu.Unlock()
		c.h.w.send(c.at, to, b)
	}
	return len(b), nil
}
