package host

import (
	"net/netip"
	"testing"
)

type fakePort struct{ closed int }

func (p *fakePort) Close() { p.closed++ }

// The router is asked only while that is on, and has every port back once a device leaves, it is
// turned off, or the server stops.
func TestRouterPortsFollowTheSwitch(t *testing.T) {
	var ports []*fakePort
	s := &Server{}
	s.routerPorts.ask = func(netip.AddrPort, func(netip.AddrPort)) routerPort {
		ports = append(ports, &fakePort{})
		return ports[len(ports)-1]
	}
	local := netip.MustParseAddrPort("192.168.1.2:50000")
	s.routerPorts.openPort(local, nil)()
	if len(ports) != 0 {
		t.Fatal("asked though it wasn't turned on")
	}
	s.SetPortMapping(true)
	leave := s.routerPorts.openPort(local, nil)
	s.routerPorts.openPort(local, nil)
	leave()
	if len(ports) != 2 || ports[0].closed != 1 || ports[1].closed != 0 {
		t.Fatalf("one of two devices left: %+v %+v", ports[0], ports[1])
	}
	s.SetPortMapping(false)
	if ports[1].closed != 1 || len(s.routerPorts.open) != 0 {
		t.Error("turned off, and a port is still open")
	}
	s.routerPorts.openPort(local, nil)()
	if len(ports) != 2 {
		t.Error("asked though it is off")
	}
}
