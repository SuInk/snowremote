package transport

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/transport/v5"

	"anyremote/internal/protocol"
)

var simSTUN = []string{"203.0.113.1:3478", "203.0.113.2:3478", "203.0.113.3:3478"}

func simServers() []protocol.ICEServer {
	var s []protocol.ICEServer
	for _, a := range simSTUN {
		s = append(s, protocol.ICEServer{URLs: []string{"stun:" + a}})
	}
	return s
}

// The ways home routers and carriers number what goes out.
var (
	home    = simKind{}             // one port whomever it talks to, answers only: most home routers
	anyone  = simKind{varies: true} // another port, any, for everyone it talks to
	counts  = simKind{varies: true, port: func(n int, _ *rand.Rand) uint16 { return uint16(20000 + n) }}
	fromSet = simKind{varies: true, port: func(_ int, r *rand.Rand) uint16 { return uint16(30720 + r.IntN(2048)) }} // a carrier's share for one customer
	byTwos  = simKind{varies: true, port: func(n int, _ *rand.Rand) uint16 { return uint16(40001 + 2*n) }}
	noUDP   = simKind{noUDP: true}
)

// far is a phone away from home and a computer at home.
type far struct {
	phone, computer simKind
	carrier         *simKind      // the computer's router is behind this one
	upnp            bool          // the computer's router opens ports
	v6              bool          // both have IPv6
	v4no            bool          // the phone has IPv6 only
	signal          time.Duration // how long a message to the other end takes
	proxy           bool          // the phone's sockets go through a proxy app
	others          bool          // other devices use both routers all along
}

type outcome struct {
	up            bool
	took          time.Duration
	host          *simHost
	phone         *simHost
	hostR         *simRouter
	phoneR        *simRouter
	a, b          *Peer // the phone's and the computer's
	opened, given atomic.Int32
	report        DirectReport
	mu            sync.Mutex
}

// try connects them; before is how it was without any help to ICE.
func (f far) try(t testing.TB, before bool, limit time.Duration) *outcome {
	t.Helper()
	w := newSimInternet(15 * time.Millisecond).stun(simSTUN...)
	o := &outcome{}
	o.phoneR = w.router("198.51.100.7", f.phone, nil)
	var carrier *simRouter
	outside := "192.0.2.9"
	if f.carrier != nil {
		carrier = w.router("192.0.2.9", *f.carrier, nil)
		outside = "10.29.144.20"
	}
	o.hostR = w.router(outside, f.computer, carrier)
	p4, p6, h6 := "10.20.30.40", "", ""
	if f.v6 {
		p6, h6 = "2408:8400:1::7", "2408:8256:1::9"
	}
	if f.v4no {
		p4 = ""
	}
	o.phone, o.host = w.host(o.phoneR, p4, p6), w.host(o.hostR, "192.168.3.75", h6)
	o.phone.wild = f.proxy
	if f.others {
		stop := make(chan struct{})
		t.Cleanup(func() { close(stop) })
		go func() {
			for i := 0; ; i++ {
				select {
				case <-stop:
					return
				case <-time.After(40 * time.Millisecond):
				}
				to := netip.AddrPortFrom(netip.MustParseAddr("203.0.113.99"), uint16(1+i%60000))
				o.phoneR.outbound(netip.MustParseAddrPort("10.20.30.99:4000"), to, nil)
				o.hostR.outbound(netip.MustParseAddrPort("192.168.3.99:4000"), to, nil)
			}
		}()
	}
	env := func(h *simHost) peerEnv {
		e := peerEnv{net: func() (transport.Net, error) { return h, nil }, nats: &natCache{}, gate: &sprayGate{}, spray: !before}
		return e
	}
	up := make(chan struct{}, 2)
	onState := func(c bool) {
		if c {
			up <- struct{}{}
		}
	}
	signal := max(f.signal, 30*time.Millisecond)
	// Messages keep their order, as on the WebSocket.
	lane := func(to func(protocol.WebRTCCandidatePayload)) func(protocol.WebRTCCandidatePayload) {
		type late struct {
			at time.Time
			c  protocol.WebRTCCandidatePayload
		}
		ch := make(chan late, 200)
		go func() {
			for l := range ch {
				time.Sleep(time.Until(l.at))
				to(l.c)
			}
		}()
		t.Cleanup(func() { time.AfterFunc(time.Second, func() { close(ch) }) })
		return func(c protocol.WebRTCCandidatePayload) { ch <- late{time.Now().Add(signal), c} }
	}
	start := time.Now()
	ready := make(chan struct{})
	a, offer, err := newOfferPeer(env(o.phone), simServers(), PeerCallbacks{
		HoldTrickle: true, OnState: onState,
		OnCandidate: lane(func(c protocol.WebRTCCandidatePayload) { <-ready; _ = o.b.AddCandidate(c) }),
		OnReport:    func(r DirectReport) { o.mu.Lock(); o.report = r; o.mu.Unlock() },
	})
	if err != nil {
		t.Fatal(err)
	}
	o.a = a
	t.Cleanup(func() { _ = a.Close() })
	a.StartTrickle()
	time.Sleep(signal)
	cb := PeerCallbacks{HoldTrickle: true, OnState: onState,
		OnCandidate: lane(func(c protocol.WebRTCCandidatePayload) { _ = a.AddCandidate(c) })}
	if f.upnp && !before {
		cb.MapPort = func(local netip.AddrPort, got func(netip.AddrPort)) func() {
			o.opened.Add(1)
			ext := o.hostR.open(local)
			time.AfterFunc(300*time.Millisecond, func() {
				if f.carrier == nil { // natmap keeps an address nobody can reach to itself
					got(ext)
				}
			})
			return func() { o.given.Add(1) }
		}
	}
	b, answer, err := newAnswerPeer(env(o.host), offer, simServers(), cb)
	if err != nil {
		t.Fatal(err)
	}
	o.b = b
	close(ready)
	t.Cleanup(func() { _ = b.Close() })
	time.AfterFunc(signal, func() { _ = a.ApplyAnswer(answer) })
	b.StartTrickle()
	for range 2 {
		select {
		case <-up:
		case <-time.After(time.Until(start.Add(limit))):
			return o
		}
	}
	o.up, o.took = true, time.Since(start)
	return o
}

// A phone away from home, a computer at home, and every kind of network they may be on: which find
// a direct way, before and now.
func TestDirectWayByNetwork(t *testing.T) {
	cases := []struct {
		name        string
		f           far
		before, now bool
	}{
		{"both steady", far{phone: home, computer: home}, true, true},
		{"both steady, computer behind a carrier too", far{phone: home, computer: home, carrier: &home}, true, true},
		{"slow messages", far{phone: home, computer: home, signal: 2500 * time.Millisecond}, true, true},
		{"IPv6, both IPv4 varying", far{phone: anyone, computer: anyone, v6: true}, true, true},
		{"IPv6 only on the phone", far{phone: anyone, computer: home, v6: true, v4no: true}, true, true},
		{"phone varies, computer's router opens a port", far{phone: anyone, computer: home, upnp: true}, false, true},
		{"both vary, computer's router opens a port", far{phone: anyone, computer: anyone, upnp: true}, false, true},
		{"phone varies counting", far{phone: counts, computer: home}, false, true},
		{"phone varies in a range", far{phone: fromSet, computer: home}, false, true},
		{"phone varies in a range, computer behind a carrier too", far{phone: fromSet, computer: home, carrier: &home, upnp: true}, false, true},
		{"computer varies counting", far{phone: home, computer: counts}, false, true},
		{"phone varies counting, through a proxy app", far{phone: counts, computer: home, proxy: true}, false, true},
		{"computer varies counting, phone through a proxy app", far{phone: home, computer: counts, proxy: true}, false, true},
		{"both vary counting", far{phone: counts, computer: counts}, false, true},
		{"both vary counting, one by twos, others on both networks", far{phone: byTwos, computer: counts, others: true}, false, true},
		{"both vary counting, slow messages", far{phone: counts, computer: byTwos, signal: 600 * time.Millisecond, others: true}, false, true},
		{"both vary, one counting", far{phone: counts, computer: anyone}, false, false},
		{"both vary", far{phone: anyone, computer: anyone}, false, false},
		{"no UDP for the phone", far{phone: noUDP, computer: home, upnp: true}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var was, is *outcome
			var wg sync.WaitGroup
			wg.Add(1)
			go func() { defer wg.Done(); was = c.f.try(t, true, 11*time.Second) }()
			is = c.f.try(t, false, 11*time.Second)
			wg.Wait()
			tell := func(o *outcome) string {
				if !o.up {
					return "none"
				}
				return o.took.Round(10 * time.Millisecond).String()
			}
			t.Logf("| %s | %s | %s |", c.name, tell(was), tell(is))
			if was.up != c.before || is.up != c.now {
				t.Errorf("before %v, now %v; want %v and %v (%s; %s)", was.up, is.up, c.before, c.now, is.b.tried(), is.b.punch.networks())
			}
		})
	}
}

// With ports handed out at random, meeting is up to chance: most times they do.
func TestRandomPortsMostlyMeet(t *testing.T) {
	t.Parallel()
	n := 12
	if s := os.Getenv("ANYREMOTE_PUNCH_TRIES"); s != "" {
		n, _ = strconv.Atoi(s)
	}
	var met atomic.Int32
	var mu sync.Mutex
	var took []time.Duration
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			o := far{phone: anyone, computer: home, carrier: &home}.try(t, false, 11*time.Second)
			if o.up {
				met.Add(1)
				mu.Lock()
				took = append(took, o.took)
				mu.Unlock()
			}
			// What it costs is bounded, met or not.
			if s := o.hostR.packets(); s > sprayPackets+600 {
				t.Errorf("the computer sent %d packets", s)
			}
			if s := o.phoneR.packets(); s > sprayPorts+900 {
				t.Errorf("the phone sent %d packets", s)
			}
			if o.phone.most > sprayPorts+20 || o.host.most > 20 {
				t.Errorf("%d sockets on the phone, %d on the computer", o.phone.most, o.host.most)
			}
		}()
	}
	wg.Wait()
	slices.Sort(took)
	t.Logf("%d of %d met", met.Load(), n)
	if len(took) > 0 {
		t.Logf("half within %v, the slowest %v", took[len(took)/2].Round(10*time.Millisecond), took[len(took)-1].Round(10*time.Millisecond))
	}
	if int(met.Load()) < n*2/3 {
		t.Errorf("only %d of %d met", met.Load(), n)
	}
}

// Pictures go both ways over a way found by trying ports, and the phone's address is told right.
func TestPicturesOverAMetPort(t *testing.T) {
	t.Parallel()
	o := far{phone: counts, computer: home}.try(t, false, 11*time.Second)
	if !o.up {
		t.Fatal("no way")
	}
	if got := o.b.RemoteIP(); got != "198.51.100.7" {
		t.Errorf("the computer sees the phone at %q", got)
	}
	if got := o.a.RemoteIP(); got != "192.0.2.9" {
		t.Errorf("the phone sees the computer at %q", got)
	}
	var came atomic.Int32
	o.a.onFrame = func(protocol.VideoFrame) { came.Add(1) }
	sent := 0
	for i := range 100 {
		if o.b.TrySendVideoFrame(protocol.VideoFrame{Codec: protocol.CodecH264, FrameSeq: uint32(i + 1), Data: make([]byte, 20000)}) == nil {
			sent++
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	if sent < 50 || int(came.Load()) < sent*95/100 {
		t.Errorf("%d of %d pictures came", came.Load(), sent)
	}
	_ = o.a.Close()
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		o.phone.mu.Lock()
		left := len(o.phone.socks)
		o.phone.mu.Unlock()
		if left == 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("%d sockets left open", left)
		}
	}
}

// Every port the router was asked for is given back when the peer closes; a device that is quickly
// reached needs none.
func TestRouterPortsAreGivenBack(t *testing.T) {
	t.Parallel()
	o := far{phone: anyone, computer: home, upnp: true}.try(t, false, 8*time.Second)
	if !o.up || o.opened.Load() != 1 {
		t.Fatalf("up %v with %d ports opened", o.up, o.opened.Load())
	}
	_ = o.b.Close()
	if o.given.Load() != 1 {
		t.Error("the port wasn't given back")
	}
	quick := far{phone: home, computer: home, upnp: true}.try(t, false, 8*time.Second)
	time.Sleep(1500 * time.Millisecond)
	if !quick.up || quick.opened.Load() != 0 {
		t.Errorf("up %v with %d ports opened: want none", quick.up, quick.opened.Load())
	}
}

func TestKindOfNetwork(t *testing.T) {
	for name, c := range map[string]struct {
		k    simKind
		want NAT
	}{
		"home": {home, NATSame}, "varies": {anyone, NATVaries}, "counts": {counts, NATVaries}, "no UDP": {noUDP, NATBlocked},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newSimInternet(5 * time.Millisecond).stun(simSTUN...)
			h := w.host(w.router("192.0.2.9", c.k, nil), "192.168.3.75", "")
			var cache natCache
			if got := cache.look(context.Background(), h, simServers()); got.kind != c.want {
				t.Errorf("%q, want %q", got.kind, c.want)
			}
		})
	}
	w := newSimInternet(time.Millisecond).stun(simSTUN...)
	six := w.host(nil, "", "2408:8400:1::7")
	if got := lookNAT(context.Background(), six, localIPv4(six), simServers()); got.kind != NATUnknown {
		t.Errorf("without IPv4 it is %q, want unknown", got.kind)
	}
	r := w.router("192.0.2.9", home, nil)
	r.kind.port = nil
	h := w.host(r, "192.168.3.75", "")
	if got := lookNAT(context.Background(), h, localIPv4(h), simServers()[:1]); got.kind != NATUnknown {
		t.Errorf("one server's word is %q, want unknown", got.kind)
	}
}

// The other end can't point the many packets at somebody else: only at an address it is reached at.
func TestAimsOnlyAtTheOtherEnd(t *testing.T) {
	pu := newPunch(peerEnv{}, nil, nil, PeerCallbacks{})
	for _, line := range []string{
		"candidate:1 1 udp 1 192.168.1.5 5000 typ host", "candidate:1 1 udp 1 100.64.0.9 5000 typ host",
		"candidate:1 1 udp 1 198.18.0.7 5000 typ host", "candidate:1 1 udp 1 fe80::1 5000 typ host", "nonsense", "",
	} {
		pu.noteRemote(line)
	}
	if len(pu.theirs) != 0 {
		t.Errorf("would aim at %v", pu.theirs)
	}
	pu.noteRemote("candidate:1 1 udp 1 198.51.100.7 5000 typ srflx raddr 0.0.0.0 rport 0")
	if len(pu.theirs) != 1 {
		t.Error("the public address isn't noted")
	}
	var g sprayGate
	a := netip.MustParseAddr("198.51.100.7")
	if !g.pass(a) || g.pass(a) || !g.pass(netip.MustParseAddr("198.51.100.8")) {
		t.Error("one address is tried once in a while, each by itself")
	}
	for range 5 { // an hour's worth, a minute and more apart
		for i := range g.past[a] {
			g.past[a][i] = g.past[a][i].Add(-2 * time.Minute)
		}
		g.pass(a)
	}
	if n := len(g.past[a]); n != sprayHourly {
		t.Errorf("tried %d times in an hour", n)
	}
	ports := likelyPorts([]uint16{65400, 1500}, sprayPackets)
	seen := map[uint16]bool{}
	for _, p := range ports {
		if p < 1024 || seen[p] {
			t.Fatalf("port %d", p)
		}
		seen[p] = true
	}
	if len(ports) != sprayPackets || ports[0] != 65401 {
		t.Errorf("%d ports from %d", len(ports), ports[0])
	}
}

// IPv6 addresses of both ends are candidates of their own, and come before what STUN found.
func TestIPv6ComesBeforeSTUN(t *testing.T) {
	w := newSimInternet(5 * time.Millisecond).stun(simSTUN...)
	r := w.router("192.0.2.9", home, nil)
	h := w.host(r, "192.168.3.75", "2408:8256:1::9")
	env := peerEnv{net: func() (transport.Net, error) { return h, nil }, nats: &natCache{}, gate: &sprayGate{}}
	prio := func(line string) (kind string, n int) {
		f := strings.Fields(line)
		n, _ = strconv.Atoi(f[3])
		kind = f[7]
		if strings.Contains(f[4], ":") {
			kind += "6"
		}
		return
	}
	for _, side := range []string{"phone", "computer"} {
		var mu sync.Mutex
		got := map[string]int{}
		cb := PeerCallbacks{OnCandidate: func(c protocol.WebRTCCandidatePayload) {
			if c.Candidate != "" {
				k, n := prio(c.Candidate)
				mu.Lock()
				got[k] = max(got[k], n)
				mu.Unlock()
			}
		}}
		p, offer, err := newOfferPeer(env, simServers(), cb)
		if err != nil {
			t.Fatal(err)
		}
		if side == "computer" {
			_ = p.Close()
			mu.Lock()
			clear(got)
			mu.Unlock()
			if p, _, err = newAnswerPeer(env, offer, simServers(), cb); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(500 * time.Millisecond)
		mu.Lock()
		if got["host6"] == 0 || got["srflx"] == 0 || got["host6"] <= got["srflx"] {
			t.Errorf("%s: %s", side, fmt.Sprint(got))
		}
		mu.Unlock()
		_ = p.Close()
	}
}

// The network this runs on (ANYREMOTE_REAL_ROUTER=1), as the app would judge it.
func TestTheRealNetwork(t *testing.T) {
	if os.Getenv("ANYREMOTE_REAL_ROUTER") == "" {
		t.Skip("set ANYREMOTE_REAL_ROUTER=1 to ask real STUN servers")
	}
	n, err := realEnv.net()
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		start := time.Now()
		seen := lookNAT(context.Background(), n, localIPv4(n), protocol.ICEServersFromURLs(protocol.DefaultSTUN()))
		t.Logf("%q after %v, %d answers", seen.kind, time.Since(start).Round(time.Millisecond), len(seen.ports))
	}
}
