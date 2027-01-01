package transport

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"
	"github.com/pion/webrtc/v4"

	"anyremote/internal/protocol"
)

// Getting through routers where ICE by itself doesn't. ICE tells each end the public port the other
// was seen with; that is enough unless one end's network gives it another port for everyone it
// talks to (NATVaries). Two things help then:
//
//   - the computer asks its router for a port that lets everyone in (PeerCallbacks.MapPort);
//   - failing that, and with the other end's port steady (NATSame), many are tried: the end whose
//     port varies opens sprayPorts ports toward the steady one, which then sends to as many as
//     sprayPackets of the ports it may have been given. A few hundred of each are likely to meet
//     (the birthday paradox; see "How NAT traversal works" by Tailscale).
//
// With both ports varying, see meet.go.
//
// The packets that look for a way are STUN indications, which nobody answers. What gets through is
// still up to ICE: only the peer has the password of the connection.
const (
	mapAfter     = time.Second             // give the usual ways a moment before opening a port of the router
	sprayAfter   = 2500 * time.Millisecond // and all of those before trying many ports
	sprayPorts   = 200
	sprayPackets = 1200
	sprayNear    = 256 // of the packets, how many go to ports just after those seen
	sprayPace    = 20 * time.Millisecond
	sprayBurst   = 4               // each sprayPace, so the whole takes 6 s
	sprayHold    = 9 * time.Second // how long the opened ports are listened to
	sprayRest    = time.Minute     // before trying many ports to the same address again
	sprayHourly  = 3               // and no more often than this in an hour
	punchFor     = 11 * time.Second
)

// peerNet is the network of one peer; it remembers the sockets ICE opened.
type peerNet struct {
	transport.Net
	mu    sync.Mutex
	conns map[netip.AddrPort]transport.UDPConn
}

func (n *peerNet) ListenUDP(network string, local *net.UDPAddr) (transport.UDPConn, error) {
	c, err := n.Net.ListenUDP(network, local)
	if err != nil {
		return nil, err
	}
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		at := unmapped(a.AddrPort())
		if ip, ok := netip.AddrFromSlice(local.IP); ok && at.Addr().IsUnspecified() {
			at = unmapped(netip.AddrPortFrom(ip, at.Port())) // physNet's through a tunnel: ICE goes by the address it asked for
		}
		n.mu.Lock()
		n.conns[at] = c
		n.mu.Unlock()
	}
	return c, nil
}

func (n *peerNet) conn(local netip.AddrPort) transport.UDPConn {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.conns[local]
}

const activeUDPBuffer = 1 << 20

// growMediaBuffers enlarges the OS UDP socket buffers for the connected ICE transport socket
// (skipping loopback and ephemeral STUN spray sockets) so Retina keyframe bursts don't overflow
// small default kernel UDP rings on Wi-Fi LANs.
func (n *peerNet) growMediaBuffers() {
	n.mu.Lock()
	conns := make([]transport.UDPConn, 0, len(n.conns))
	for at, c := range n.conns {
		if !at.Addr().IsLoopback() {
			conns = append(conns, c)
		}
	}
	n.mu.Unlock()
	for _, c := range conns {
		if b, ok := any(c).(interface{ SetReadBuffer(int) error }); ok {
			_ = b.SetReadBuffer(activeUDPBuffer)
		}
		if b, ok := any(c).(interface{ SetWriteBuffer(int) error }); ok {
			_ = b.SetWriteBuffer(activeUDPBuffer)
		}
	}
}

// asked is local by the address the socket was asked for with, when it says none itself.
func (n *peerNet) asked(local netip.AddrPort) netip.AddrPort {
	if !local.Addr().IsUnspecified() {
		return local
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for at := range n.conns {
		if at.Port() == local.Port() && at.Addr().Is4() {
			return at
		}
	}
	return local
}

func unmapped(a netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(a.Addr().Unmap().WithZone(""), a.Port())
}

// sprayGate keeps one address from being tried with many ports again and again.
type sprayGate struct {
	mu   sync.Mutex
	past map[netip.Addr][]time.Time
	cut  map[netip.Addr]time.Time // from these addresses of ours the network stopped answering
}

// halt has nothing more tried from this address of ours for an hour.
func (g *sprayGate) halt(from netip.Addr) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cut == nil {
		g.cut = map[netip.Addr]time.Time{}
	}
	g.cut[from] = time.Now()
}

func (g *sprayGate) halted(from netip.Addr) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	at, ok := g.cut[from]
	return ok && time.Since(at) < time.Hour
}

func (g *sprayGate) pass(to netip.Addr) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := time.Now()
	for a, past := range g.past {
		if past = slices.DeleteFunc(past, func(t time.Time) bool { return now.Sub(t) >= time.Hour }); len(past) == 0 {
			delete(g.past, a)
		} else {
			g.past[a] = past
		}
	}
	past := g.past[to]
	if len(past) >= sprayHourly || len(past) > 0 && now.Sub(past[len(past)-1]) < sprayRest {
		return false
	}
	if g.past == nil {
		g.past = map[netip.Addr][]time.Time{}
	}
	g.past[to] = append(past, now)
	return true
}

// peerEnv is what a peer works with; tests replace it.
type peerEnv struct {
	net   func() (transport.Net, error)
	nats  *natCache
	gate  *sprayGate
	spray bool
}

var realEnv = peerEnv{
	net:   func() (transport.Net, error) { return newPhysNet() },
	nats:  &nats,
	gate:  &sprayGate{},
	spray: true,
}

// punch is the part of a Peer that helps ICE.
type punch struct {
	env     peerEnv
	net     *peerNet
	servers []protocol.ICEServer
	mapPort func(netip.AddrPort, func(netip.AddrPort)) func()
	ctx     context.Context
	cancel  context.CancelFunc
	news    chan struct{} // something below changed

	mu       sync.Mutex
	begun    bool
	hosts    []netip.AddrPort                  // our own IPv4 sockets
	publics  map[netip.AddrPort]netip.AddrPort // and by socket, how the internet sees them
	theirs   []netip.AddrPort                  // the other end's public addresses
	here     natSeen
	looked   bool
	there    NAT
	told     bool   // the other end said what it is on
	aim      string // the other end asks to be aimed at there
	aimed    []uint16
	aimDone  bool
	relayed  netip.AddrPort // the relay's address, and where it leads
	relayTo  netip.AddrPort
	unmap    []func()
	mapped   bool
	sprayed  int         // packets sent
	meets    chan string // where the other end says it will be, see meet.go
	cut      bool        // the network stopped answering, so trying ports ended
	onReport func(DirectReport)
}

func newPunch(env peerEnv, n transport.Net, servers []protocol.ICEServer, cb PeerCallbacks) *punch {
	pu := &punch{env: env, servers: servers, mapPort: cb.MapPort, onReport: cb.OnReport, news: make(chan struct{}, 1), meets: make(chan string, meetRounds+1),
		net:     &peerNet{Net: n, conns: map[netip.AddrPort]transport.UDPConn{}},
		publics: map[netip.AddrPort]netip.AddrPort{}}
	pu.ctx, pu.cancel = context.WithCancel(context.Background())
	return pu
}

func (pu *punch) wake() {
	select {
	case pu.news <- struct{}{}:
	default:
	}
}

func (pu *punch) close() {
	pu.cancel()
	pu.mu.Lock()
	unmap := pu.unmap
	pu.unmap = nil
	pu.mu.Unlock()
	for _, f := range unmap {
		f()
	}
}

// noteLocal remembers a candidate of ours.
func (pu *punch) noteLocal(c *webrtc.ICECandidate) {
	ip, err := netip.ParseAddr(c.Address)
	if err != nil || !ip.Is4() {
		return
	}
	at := netip.AddrPortFrom(ip, c.Port)
	pu.mu.Lock()
	defer pu.mu.Unlock()
	switch c.Typ {
	case webrtc.ICECandidateTypeHost:
		pu.hosts = append(pu.hosts, at)
	case webrtc.ICECandidateTypeSrflx:
		if rel, err := netip.ParseAddr(c.RelatedAddress); err == nil {
			pu.publics[pu.net.asked(netip.AddrPortFrom(rel, c.RelatedPort))] = at
		}
	}
	pu.wake()
}

// noteRemote remembers a candidate of the other end's.
func (pu *punch) noteRemote(line string) {
	f := strings.Fields(line) // foundation component protocol priority address port "typ" type …
	if len(f) < 8 {
		return
	}
	at, err := netip.ParseAddrPort(net.JoinHostPort(f[4], f[5]))
	if err != nil || !publicIPv4(at.Addr()) {
		return
	}
	pu.mu.Lock()
	defer pu.mu.Unlock()
	if len(pu.theirs) < maxBufferedCands && !slices.Contains(pu.theirs, at) {
		pu.theirs = append(pu.theirs, at)
	}
	pu.wake()
}

func publicIPv4(ip netip.Addr) bool {
	return ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !cgnatPrefix.Contains(ip) && !proxyPrefix.Contains(ip)
}

// help is what the other end says besides its candidates.
func (p *Peer) help(m protocol.WebRTCCandidatePayload) {
	pu := p.punch
	pu.mu.Lock()
	if m.NAT != "" {
		pu.there, pu.told = NAT(m.NAT), true
	}
	if m.Aim != "" {
		pu.aim = m.Aim
	}
	if m.Aimed != nil {
		pu.aimed, pu.aimDone = m.Aimed[:min(len(m.Aimed), 16)], true
	}
	pu.mu.Unlock()
	if m.Meet != "" {
		select {
		case pu.meets <- m.Meet:
		default:
		}
	}
	pu.wake()
	if m.NAT != "" {
		p.report()
	}
}

// startPunch begins helping ICE along, once.
func (p *Peer) startPunch() {
	pu := p.punch
	pu.mu.Lock()
	begun := pu.begun
	pu.begun = true
	pu.mu.Unlock()
	if !begun && !noDirect() {
		go p.punchThrough()
	}
}

func (p *Peer) punchThrough() {
	pu := p.punch
	start := time.Now()
	ctx, cancel := context.WithTimeout(pu.ctx, punchFor)
	defer cancel()
	go func() {
		// Also when the direct way is up by then: it is worth knowing should it drop.
		seen := pu.env.nats.look(pu.ctx, pu.net.Net, pu.servers)
		if pu.ctx.Err() != nil {
			return
		}
		pu.mu.Lock()
		pu.here, pu.looked = seen, true
		pu.mu.Unlock()
		pu.wake()
		p.emit(protocol.WebRTCCandidatePayload{NAT: string(seen.kind)})
		p.report()
	}()
	var asked, answered, watched bool
	// may says whether many ports may be tried now, and has it end when the network can't take it.
	may := func(here natSeen, to netip.Addr) bool {
		if pu.env.gate.halted(here.local) || !pu.env.gate.pass(to) {
			return false
		}
		watched = watched || pu.watch(ctx, here, cancel)
		return watched
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-pu.news:
		}
		if p.IsConnected() {
			return
		}
		if time.Since(start) >= mapAfter {
			p.openRouter()
		}
		if !pu.env.spray {
			continue
		}
		pu.mu.Lock()
		here, there, looked := pu.here, pu.there, pu.looked
		aim, aimed, aimDone := pu.aim, pu.aimed, pu.aimDone
		theirs := slices.Clone(pu.theirs)
		pu.mu.Unlock()
		switch {
		case !looked:
		case here.kind == NATVaries && aim != "" && !answered:
			answered = true
			if at, err := netip.ParseAddrPort(aim); err == nil && slices.Contains(theirs, at) && may(here, at.Addr()) {
				p.openMany(ctx, here, at)
			}
		case here.kind.easy() && there == NATVaries && !asked && time.Since(start) >= sprayAfter && len(theirs) > 0:
			local, public := pu.steady(here.local)
			if local == nil {
				continue
			}
			asked = true
			if !may(here, theirs[0].Addr()) {
				continue
			}
			p.emit(protocol.WebRTCCandidatePayload{Aim: public.String()})
			// The one who hears it answers when its ports are open.
			for !aimDone && ctx.Err() == nil && !p.IsConnected() {
				select {
				case <-pu.news:
				case <-tick.C:
				case <-ctx.Done():
				}
				pu.mu.Lock()
				aimed, aimDone = pu.aimed, pu.aimDone
				pu.mu.Unlock()
			}
			if aimDone {
				p.spray(ctx, local, theirs, aimed)
			}
		case here.kind == NATVaries && there == NATVaries && !asked && time.Since(start) >= sprayAfter && len(theirs) > 0:
			asked = true
			if may(here, theirs[0].Addr()) {
				p.meet(ctx, here)
			}
		}
	}
}

// openRouter asks the router for a port to each of our sockets, and tells the other end of it as of
// any other candidate.
func (p *Peer) openRouter() {
	pu := p.punch
	pu.mu.Lock()
	hosts := pu.hosts
	first := !pu.mapped && len(hosts) > 0
	pu.mapped = pu.mapped || first
	pu.mu.Unlock()
	if pu.mapPort == nil || !first {
		return
	}
	for _, h := range hosts {
		if !h.Addr().IsPrivate() {
			continue
		}
		release := pu.mapPort(h, func(public netip.AddrPort) {
			mid, line := "0", uint16(0)
			p.emit(protocol.WebRTCCandidatePayload{
				Candidate: fmt.Sprintf("candidate:%d 1 udp %d %s %d typ srflx raddr 0.0.0.0 rport 0",
					1+int(public.Port()), 100<<24|65535<<8|255, public.Addr(), public.Port()),
				SDPMid: &mid, SDPMLineIndex: &line,
			})
		})
		pu.mu.Lock()
		closed := pu.ctx.Err() != nil
		if !closed {
			pu.unmap = append(pu.unmap, release)
		}
		pu.mu.Unlock()
		if closed {
			release()
		}
	}
}

// steady is a socket ICE uses whose public address everyone sees the same, and that address.
func (pu *punch) steady(local netip.Addr) (transport.UDPConn, netip.AddrPort) {
	pu.mu.Lock()
	defer pu.mu.Unlock()
	for l, public := range pu.publics {
		if c := pu.net.conn(l); c != nil && l.Addr() == local && publicIPv4(public.Addr()) {
			return c, public
		}
	}
	for _, h := range pu.hosts {
		if c := pu.net.conn(h); c != nil && h.Addr() == local && publicIPv4(h.Addr()) {
			return c, h
		}
	}
	return nil, netip.AddrPort{}
}

func hello() []byte {
	m, err := stun.Build(stun.TransactionID, stun.NewType(stun.MethodBinding, stun.ClassIndication))
	if err != nil {
		return nil
	}
	return m.Raw
}

// spray sends to many ports of the other end, near the ones it was seen with first.
func (p *Peer) spray(ctx context.Context, conn transport.UDPConn, theirs []netip.AddrPort, seen []uint16) {
	to := theirs[0].Addr()
	for _, t := range theirs {
		if t.Addr() == to {
			seen = append(seen, t.Port())
		}
	}
	msg := hello()
	tick := time.NewTicker(sprayPace)
	defer tick.Stop()
	n := 0
	defer func() {
		p.punch.mu.Lock()
		p.punch.sprayed = n
		p.punch.mu.Unlock()
	}()
	for _, port := range likelyPorts(seen, sprayPackets) {
		if n%sprayBurst == 0 {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			if p.IsConnected() {
				return
			}
		}
		_, _ = conn.WriteTo(msg, &net.UDPAddr{IP: to.AsSlice(), Port: int(port)})
		n++
	}
}

// likelyPorts are n different ports to try: those after the newest one seen, as many routers count
// up or hand out a range, then any.
func likelyPorts(seen []uint16, n int) []uint16 {
	const lowest = 1024
	out, had := make([]uint16, 0, n), map[uint16]bool{}
	add := func(p int) {
		if p >= lowest && p <= 65535 && !had[uint16(p)] && len(out) < n {
			had[uint16(p)] = true
			out = append(out, uint16(p))
		}
	}
	if len(seen) > 0 {
		top := int(slices.Max(seen))
		for d := 1; d <= sprayNear; d++ {
			add(top + d)
		}
	}
	for len(out) < n {
		add(lowest + rand.IntN(65536-lowest))
	}
	return out
}

// openMany opens many ports of our network toward at, and tells the other end to try them. The first
// one something comes back on is joined to ICE by a relay.
func (p *Peer) openMany(ctx context.Context, here natSeen, at netip.AddrPort) {
	ctx, cancel := context.WithTimeout(ctx, sprayHold)
	got := p.listenMany(ctx, here.local, at, sprayPorts, false)
	ports := here.ports
	if ports == nil {
		ports = []uint16{}
	}
	p.emit(protocol.WebRTCCandidatePayload{Aimed: ports})
	go func() {
		defer cancel()
		if way := <-got; way != nil {
			p.relay(way, here.local, at)
		}
	}()
}

// listenMany opens n sockets toward at and gives the first one something comes back on; the others
// are closed then, and all of them, with nil given, when ctx ends first. With again, each sends
// a few times, should the first be lost.
func (p *Peer) listenMany(ctx context.Context, local netip.Addr, at netip.AddrPort, n int, again bool) <-chan transport.UDPConn {
	msg, to := hello(), net.UDPAddrFromAddrPort(at)
	var once sync.Once
	var conns []transport.UDPConn
	for range n {
		c, err := p.punch.net.Net.ListenUDP("udp4", &net.UDPAddr{IP: local.AsSlice()})
		if err != nil {
			break
		}
		conns = append(conns, c)
	}
	hit := make(chan transport.UDPConn, 1)
	var wg sync.WaitGroup
	for i, c := range conns {
		if i%50 == 49 {
			time.Sleep(sprayPace) // not all in one burst
		}
		_, _ = c.WriteTo(msg, to)
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 1500)
			for {
				_, from, err := c.ReadFrom(buf)
				if err != nil {
					return
				}
				if a, ok := from.(*net.UDPAddr); ok && unmapped(a.AddrPort()) == at {
					once.Do(func() { hit <- c })
					return
				}
			}
		}()
	}
	out := make(chan transport.UDPConn, 1)
	go func() {
		defer close(out)
		var way transport.UDPConn
		var resend <-chan time.Time
		if again {
			tick := time.NewTicker(meetHold / 4)
			defer tick.Stop()
			resend = tick.C
		}
		for sent, waiting := 1, true; waiting; {
			select {
			case way = <-hit:
				waiting = false
			case <-ctx.Done():
				waiting = false
			case <-resend:
				if sent++; sent > 3 {
					resend = nil
				}
				for _, c := range conns {
					_, _ = c.WriteTo(msg, to)
				}
			}
		}
		past := time.Unix(1, 0)
		for _, c := range conns {
			if c == way {
				_ = c.SetReadDeadline(past) // its reader leaves; the relay reads it from now on
			} else {
				_ = c.Close()
			}
		}
		wg.Wait()
		if way != nil {
			_ = way.SetReadDeadline(time.Time{})
			_, _ = way.WriteTo(msg, to) // the other end may not have heard anything yet
			out <- way
		}
	}()
	return out
}

// relay joins way, a socket whose packets reach at, to ICE: a socket of this device that stands for
// the other end. ICE's packets to it go on to at, and what comes from at goes back to ICE.
func (p *Peer) relay(way transport.UDPConn, local netip.Addr, at netip.AddrPort) {
	near, err := p.punch.net.Net.ListenUDP("udp4", &net.UDPAddr{IP: local.AsSlice()})
	if err != nil {
		_ = way.Close()
		return
	}
	stop := func() { _ = near.Close(); _ = way.Close() }
	context.AfterFunc(p.punch.ctx, stop)
	self := netip.AddrPortFrom(local, uint16(near.LocalAddr().(*net.UDPAddr).Port))
	p.punch.mu.Lock()
	p.punch.relayed, p.punch.relayTo = self, at
	p.punch.mu.Unlock()
	to := net.UDPAddrFromAddrPort(at)
	ice := make(chan net.Addr, 1) // the one socket of ICE that uses the relay: the first that does
	go func() {
		defer stop()
		var from *net.UDPAddr
		buf := make([]byte, 2048)
		for {
			n, a, err := near.ReadFrom(buf)
			if err != nil {
				return
			}
			u, ok := a.(*net.UDPAddr)
			if !ok {
				continue
			}
			if from == nil {
				if p.punch.net.conn(unmapped(u.AddrPort())) == nil {
					continue // not ours
				}
				from = u
				ice <- u
			}
			if u.Port == from.Port && u.IP.Equal(from.IP) {
				_, _ = way.WriteTo(buf[:n], to)
			}
		}
	}()
	go func() {
		defer stop()
		var back net.Addr
		buf := make([]byte, 2048)
		for {
			n, a, err := way.ReadFrom(buf)
			if err != nil {
				return
			}
			if back == nil {
				select {
				case back = <-ice:
				default:
					continue
				}
			}
			if u, ok := a.(*net.UDPAddr); ok && unmapped(u.AddrPort()) == at {
				_, _ = near.WriteTo(buf[:n], back)
			}
		}
	}()
	mid, line := "0", uint16(0)
	_ = p.AddCandidate(protocol.WebRTCCandidatePayload{
		Candidate: fmt.Sprintf("candidate:1 1 udp %d %s %d typ host", 126<<24|1<<8|255, self.Addr(), self.Port()),
		SDPMid:    &mid, SDPMLineIndex: &line,
	})
}

// DirectReport says how the direct way went and why, without any address.
type DirectReport struct {
	Up     bool
	Failed bool // ICE gave up
	Here   NAT
	There  NAT
	Known  bool // Here is known: it takes a moment
	Told   bool // There is
}

func (p *Peer) reportNow(failed bool) {
	pu := p.punch
	if pu.onReport == nil {
		return
	}
	pu.mu.Lock()
	r := DirectReport{Up: p.IsConnected(), Failed: failed, Here: pu.here.kind, There: pu.there, Known: pu.looked, Told: pu.told}
	pu.mu.Unlock()
	pu.onReport(r)
}

func (p *Peer) report() { p.reportNow(false) }

// networks says what both ends are on, for the log: no addresses.
func (pu *punch) networks() string {
	name := func(n NAT) string {
		if n == NATUnknown {
			return "unknown"
		}
		return string(n)
	}
	pu.mu.Lock()
	defer pu.mu.Unlock()
	s := fmt.Sprintf("NAT here %s, there %s", name(pu.here.kind), name(pu.there))
	if pu.sprayed > 0 {
		s += fmt.Sprintf(", %d ports tried", pu.sprayed)
	}
	if pu.cut {
		s += ", stopped as the network fell silent"
	}
	return s
}
