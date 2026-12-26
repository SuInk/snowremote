package transport

import (
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCountsUp(t *testing.T) {
	for _, c := range []struct {
		ports []uint16
		step  int
	}{
		{[]uint16{100, 101, 102}, 1}, {[]uint16{100, 102, 106}, 2}, {[]uint16{100, 103, 105}, 1}, {[]uint16{100, 108, 116}, 8},
		{[]uint16{100, 101}, 0}, {[]uint16{100, 100, 100}, 0}, {[]uint16{102, 101, 100}, 0}, {[]uint16{100, 5000, 5001}, 0}, {nil, 0},
	} {
		if step, ok := countsUp(c.ports); step != c.step && ok || ok != (c.step > 0) {
			t.Errorf("%v: %d %v, want %d", c.ports, step, ok, c.step)
		}
	}
}

// Both ends come to a port the other named, and it costs little.
func TestMeetingCostsLittle(t *testing.T) {
	t.Parallel()
	o := far{phone: counts, computer: byTwos}.try(t, false, 11*time.Second)
	if !o.up {
		t.Fatalf("no way (%s; %s)", o.b.tried(), o.b.punch.networks())
	}
	if o.phone.most > meetPorts+20 || o.host.most > meetPorts+20 {
		t.Errorf("%d and %d sockets", o.phone.most, o.host.most)
	}
	if a, b := o.a.RemoteIP(), o.b.RemoteIP(); a != "192.0.2.9" || b != "198.51.100.7" {
		t.Errorf("they see each other at %q and %q", a, b)
	}
}

// The other end can't have us open ports toward somebody else.
func TestMeetsOnlyTheOtherEnd(t *testing.T) {
	pu := newPunch(peerEnv{}, nil, nil, PeerCallbacks{})
	pu.noteRemote("candidate:1 1 udp 1 198.51.100.7 5000 typ srflx raddr 0.0.0.0 rport 0")
	for s, want := range map[string]bool{"198.51.100.7:6000": true, "198.51.100.8:6000": false, "192.168.1.1:53": false, meetNot: false, "": false} {
		if _, ok := pu.meeting(s); ok != want {
			t.Errorf("%q: %v", s, ok)
		}
	}
}

// A router that cuts a device off for opening many ports: it ends at once and isn't tried again
// from there, while a quiet network's silence alone isn't taken for that.
func TestStopsWhenTheNetworkFallsSilent(t *testing.T) {
	t.Parallel()
	strict := func(k simKind) simKind { k.flood = 100; return k }
	var wg sync.WaitGroup
	defer wg.Wait()
	wg.Add(1)
	go func() {
		defer wg.Done()
		fine := far{phone: counts, computer: anyone}.try(t, false, 9*time.Second) // they try and don't meet
		g := fine.a.punch.env.gate
		g.mu.Lock()
		tried := len(g.past)
		g.mu.Unlock()
		if n := fine.a.punch.networks(); tried != 1 || strings.Contains(n, "silent") {
			t.Errorf("a network that answers was taken for one that doesn't: %s, %d tried", n, tried)
		}
	}()
	// The phone's is cut off as it opens its ports, so nothing gets in there.
	o := far{phone: strict(anyone), computer: strict(home)}.try(t, false, 9*time.Second)
	if o.up {
		t.Fatal("met through a router that lets nothing pass")
	}
	for name, p := range map[string]*Peer{"phone": o.a, "computer": o.b} {
		pu := p.punch
		pu.mu.Lock()
		sent, cut := pu.sprayed, pu.cut
		pu.mu.Unlock()
		if !cut || sent > 600 {
			t.Errorf("%s: cut %v after %d packets", name, cut, sent)
		}
		if !pu.env.gate.halted(pu.here.local) || pu.env.gate.halted(netip.MustParseAddr("192.168.9.9")) {
			t.Errorf("%s: not tried again from that network, and only that one", name)
		}
	}
}
