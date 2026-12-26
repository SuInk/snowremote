// Package natmap asks the router to pass one UDP port on to this computer (NAT-PMP, PCP or
// UPnP-IGD), so that a device away from home gets through where hole punching alone doesn't: when
// the device's own network gives it another port for every address it talks to.
//
// It uses the client that comes with the built-in Tailscale. Only UDP is ever asked for, and only
// the port it is given: WebRTC's own socket, which answers nobody without the password of the
// connection. The port the app listens on for connections is never opened.
package natmap

import (
	"context"
	"log"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tailscale.com/net/netmon"
	"tailscale.com/net/portmapper"
	"tailscale.com/net/portmapper/portmappertype"
	"tailscale.com/util/eventbus"
)

const (
	renewEvery = time.Minute             // how often a mapping is looked at; it lasts 2 hours and is renewed after one
	askTime    = 5500 * time.Millisecond // the longest the client works on a mapping it was asked for
)

// Mapping is a port of the router, or the wish for one. Close gives it back.
type Mapping struct {
	cancel context.CancelFunc
	state  atomic.Value // string, of State
}

// State is what came of it: "" while asking, "upnp", "pmp" or "pcp" when there is a port, "none" when
// the router offers none, "double-nat" when it has no public address itself.
func (m *Mapping) State() string {
	s, _ := m.state.Load().(string)
	return s
}

// gateway finds the router and this computer's address on its network; replaced in tests.
var gateway = netmon.LikelyHomeRouterIP

// releasing are the mappings being given back.
var releasing sync.WaitGroup

// Open asks for a port of the router that leads to local, a UDP socket of this computer. It returns
// at once; got is called with the public address when there is one, and again when it changes.
func Open(local netip.AddrPort, got func(public netip.AddrPort)) *Mapping {
	ctx, cancel := context.WithCancel(context.Background())
	m := &Mapping{cancel: cancel}
	releasing.Add(1)
	go func() {
		defer releasing.Done()
		m.run(ctx, local, got)
	}()
	return m
}

// Close gives the port back, in the background: see Wait.
func (m *Mapping) Close() { m.cancel() }

// Wait waits until the ports of the closed mappings are given back, but no longer than limit: a port
// that isn't runs out by itself within 2 hours.
func Wait(limit time.Duration) {
	done := make(chan struct{})
	go func() { releasing.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

func (m *Mapping) end(state, why string) {
	m.state.Store(state)
	log.Printf("[natmap] %s", why)
}

func (m *Mapping) run(ctx context.Context, local netip.AddrPort, got func(netip.AddrPort)) {
	if _, self, ok := gateway(); !ok || self != local.Addr() || local.Port() == 0 {
		m.state.Store("none") // another network than the router's
		return
	}
	bus := eventbus.New()
	defer bus.Close()
	events := eventbus.Subscribe[portmappertype.Mapping](bus.Client("natmap"))
	var forever atomic.Bool
	c := portmapper.NewClient(portmapper.Config{
		EventBus: bus, NetMon: netmon.NewStatic(),
		// The client's own lines have addresses in them. One of them is the only word it gives that
		// the router keeps ports for good: one that isn't given back, after a crash, would stay.
		DebugKnobs: &portmapper.DebugKnobs{VerboseLogs: true},
		Logf: func(format string, _ ...any) {
			if strings.HasPrefix(format, "addAnyPortMapping: errcode=") {
				forever.Store(true)
			}
		},
	})
	c.SetGatewayLookupFunc(gateway)
	c.SetLocalPort(local.Port())
	defer c.Close()

	if r, err := c.Probe(ctx); ctx.Err() != nil {
		return
	} else if err != nil || !r.PMP && !r.PCP && !r.UPnP {
		m.end("none", "the router opens no ports")
		return
	}
	var asked time.Time
	ask := func() {
		if _, ok := c.GetCachedMappingOrStartCreatingOne(); !ok {
			asked = time.Now()
		}
	}
	// The client doesn't take back what it is still being given when it is closed.
	defer func() {
		for !c.HaveMapping() && time.Since(asked) < askTime {
			time.Sleep(20 * time.Millisecond)
		}
	}()
	ask()
	tick := time.NewTicker(renewEvery)
	defer tick.Stop()
	var last netip.AddrPort
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			ask()
		case ev := <-events.Events():
			switch {
			case forever.Load():
				m.end("none", "the router opens ports only for good: giving it back")
				return
			case !public(ev.External.Addr()):
				m.end("double-nat", "the router has no public address itself: giving the port back")
				return
			case ev.External != last:
				last = ev.External
				m.end(ev.Type, "the router opened a UDP port ("+ev.Type+")")
				got(ev.External)
			}
		}
	}
}

var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"), // a carrier's own network
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), // proxies' made-up addresses
	netip.MustParsePrefix("240.0.0.0/4"),
}

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.Is4() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
