package host

import (
	"net/netip"
	"sync"
	"time"

	"anyremote/internal/natmap"
)

// routerPorts are the router's ports opened for devices' direct connections, one for each that
// needs it, for as long as it is connected. They lead to WebRTC's own UDP sockets only.
type routerPorts struct {
	mu   sync.Mutex
	on   bool
	open map[routerPort]struct{}
	ask  func(local netip.AddrPort, got func(netip.AddrPort)) routerPort // natmap.Open, except in tests
}

type routerPort interface{ Close() }

// SetPortMapping lets this computer ask its router for ports for direct connections (off until
// called). Off gives back those that are open.
func (s *Server) SetPortMapping(on bool) {
	r := &s.routerPorts
	r.mu.Lock()
	r.on = on
	var back []routerPort
	if !on {
		for m := range r.open {
			back = append(back, m)
		}
		clear(r.open)
	}
	r.mu.Unlock()
	for _, m := range back {
		m.Close()
	}
}

// openPort is transport.PeerCallbacks.MapPort.
func (r *routerPorts) openPort(local netip.AddrPort, got func(netip.AddrPort)) (giveBack func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.on {
		return func() {}
	}
	var m routerPort
	if r.ask != nil {
		m = r.ask(local, got)
	} else {
		m = natmap.Open(local, got)
	}
	if r.open == nil {
		r.open = map[routerPort]struct{}{}
	}
	r.open[m] = struct{}{}
	return func() {
		r.mu.Lock()
		delete(r.open, m)
		r.mu.Unlock()
		m.Close()
	}
}

// giveBackPorts waits, when the server stops, until the router has its ports back, but not long.
func giveBackPorts() { natmap.Wait(2 * time.Second) }
