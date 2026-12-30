package mobilecore

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

func TestOlderDirectHostOnlyNeedsUpdateForPairing(t *testing.T) {
	h := protocol.HostInfo{}
	if upgradeForPairing(h, "lan") {
		t.Fatal("unknown host treated as outdated")
	}
	h.Version = protocol.ProtocolVersion
	if !upgradeForPairing(h, "lan") || upgradeForPairing(h, "group") {
		t.Fatal("expected an optional upgrade hint only for older direct hosts")
	}
	h.DeviceGroup = true
	if upgradeForPairing(h, "lan") {
		t.Fatal("updated host still shows upgrade")
	}
}

type probeHost struct {
	s  *host.Server
	m  *fakeMac
	ep string
}

func newProbeHost(t *testing.T) probeHost {
	m := &fakeMac{}
	s, e := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "13572468", Platform: m, Advertise: false})
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if e = s.Start(ctx); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Shutdown() })
	return probeHost{s, m, fmt.Sprintf("127.0.0.1:%d", s.Port())}
}

func (p probeHost) received() []float64 {
	p.m.mu.Lock()
	defer p.m.mu.Unlock()
	var a []float64
	for _, ev := range p.m.inputs {
		if ev.Kind == protocol.InputMouseDown {
			a = append(a, ev.RX)
		}
	}
	return a
}

// All three hosts deliberately expose the same window ID.
func TestSwitchAndSplit(t *testing.T) {
	a, b, third := newProbeHost(t), newProbeHost(t), newProbeHost(t)
	wait := func(why string, f func() bool) {
		t.Helper()
		end := time.Now().Add(8 * time.Second)
		for !f() {
			if time.Now().After(end) {
				t.Fatalf("%s A:%v B:%v", why, a.received(), b.received())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	r := &recorder{}
	c, err := NewCore(t.TempDir(), "phone", r)
	if err != nil {
		t.Fatal(err)
	}
	defer c.DisconnectRetained("")
	defer c.Disconnect()
	trustOn(t, c, a.ep, "13572468")
	trustOn(t, c, b.ep, "13572468")
	trustOn(t, c, third.ep, "13572468")
	open := func(h probeHost) {
		c.SetExpectedHost(h.s.HostID())
		c.Connect(h.ep)
		wait("connect", func() bool { s := r.last(); return s.Phase == PhaseConnected && s.Host.HostID == h.s.HostID() })
	}
	open(third)
	background := c.client()
	open(a)
	first := c.client()
	open(b)
	second := c.client()
	if len(c.sessions.List()) != 2 || !c.sessions.Has(a.s.HostID()) || len(a.s.ActiveClients()) != 1 {
		t.Fatal("A dropped on switch")
	}
	if c.OpenSplit("unknown", nil) != nil {
		t.Fatal("opened unknown host")
	}
	side := c.OpenSplit(a.s.HostID(), &recorder{})
	if side == nil || side.client() != first || c.OpenSplit(a.s.HostID(), nil) != nil {
		t.Fatal("expected exclusive reuse of A")
	}
	defer side.CloseSplit()
	s1, s2 := &frameRecorder{}, &frameRecorder{}
	side.SetWindowSink(42, s1)
	c.SetWindowSink(42, s2)
	side.StartStreamAlongside(42, 30, 1280, 70, false)
	c.StartStream(42, 30, 1280, 70, false)
	wait("same window ID on different hosts", func() bool { return s1.count() > 4 && s2.count() > 4 })
	tap := func(c *Core, id string, x float64) {
		raw, _ := json.Marshal(protocol.InputEvent{WindowID: 42, Kind: protocol.InputMouseDown, RX: x, RY: .5, ClickCount: 1})
		c.SendHostInput(id, string(raw))
	}
	tap(side, a.s.HostID(), .25)
	tap(c, a.s.HostID(), .5) // delayed event from the old pane
	tap(c, b.s.HostID(), .75)
	wait("two mobile taps", func() bool {
		return slices.Equal(a.received(), []float64{.25}) && slices.Equal(b.received(), []float64{.75})
	})
	if !c.sessions.Has(third.s.HostID()) || len(third.s.ActiveClients()) != 1 || len(third.received()) != 0 {
		t.Fatal("split affected the third computer")
	}
	before := s2.count()
	side.CloseSplit()
	wait("second mobile session alive", func() bool { return !a.s.InUse() && len(a.s.ActiveClients()) == 1 && s2.count() >= before+5 })
	c.SetExpectedHost(a.s.HostID())
	c.Connect("") // no discovery result, but the original route is still alive
	wait("switch back to A", func() bool { return r.last().Phase == PhaseConnected })
	if c.client() != first {
		t.Fatal("redialed A")
	}
	open(b)
	if c.client() != second {
		t.Fatal("redialed B")
	}
	c.DisconnectRetained(a.s.HostID())
	wait("close only A", func() bool { return len(a.s.ActiveClients()) == 0 && len(b.s.ActiveClients()) == 1 })
	open(a)
	b.s.DisconnectClient(c.DeviceID())
	wait("B disconnected remotely", func() bool { return !c.sessions.Has(b.s.HostID()) && c.client() != nil })
	open(third)
	if c.client() != background {
		t.Fatal("redialed the third computer")
	}
}
