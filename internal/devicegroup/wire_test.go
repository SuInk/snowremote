package devicegroup

import (
	"slices"
	"testing"

	"anyremote/internal/auth"
)

func TestGroupEndpointPorts(t *testing.T) {
	const id = "0123456789abcdef"
	if ep := Endpoint(id); ep != id+".group.invalid:24946" || Target(ep) != id {
		t.Fatalf("unexpected group endpoint %q", ep)
	}
	if Target(id+".group.invalid:7890") != id {
		t.Fatal("saved group endpoint no longer recognized")
	}
	if Target(id+".group.invalid:1234") != "" {
		t.Fatal("unexpected port accepted as group endpoint")
	}
}

func TestCleanLANAddrsAndWithRelayOrder(t *testing.T) {
	cleaned := CleanLANAddrs([]string{
		"192.168.10.20:24946",
		"8.8.8.8:24946",
		"127.0.0.1:24946",
		"100.64.1.9:24946",
		"10.0.0.7:24946",
		"192.168.10.20:24946",
	})
	if !slices.Equal(cleaned, []string{"192.168.10.20:24946", "10.0.0.7:24946"}) {
		t.Fatalf("CleanLANAddrs = %v", cleaned)
	}

	st, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	c := New(st, "ios")
	const hostID = "0123456789abcdef"
	c.state.Devices = []Device{{
		ID:       hostID,
		Online:   true,
		Host:     true,
		LANAddrs: []string{"192.168.10.20:24946"},
	}}
	routes := c.WithRelay(nil, hostID)
	want := []string{"192.168.10.20:24946", Endpoint(hostID)}
	if !slices.Equal(routes, want) {
		t.Fatalf("WithRelay = %v, want %v", routes, want)
	}

	c.state.Devices[0].Online = false
	c.state.Devices[0].LANAddrs = nil
	if got := c.WithRelay(nil, hostID); !slices.Equal(got, []string{Endpoint(hostID)}) {
		t.Fatalf("lost relay while the watch reconnects: %v", got)
	}
	c.state.Connected = true
	if got := c.WithRelay(nil, hostID); len(got) != 0 {
		t.Fatalf("dialing a confirmed offline host: %v", got)
	}

	dev := c.self
	dev.LANAddrs = []string{"192.168.10.20:24946"}
	p := sign(st.Identity(), dev, "", "nonce", "watch")
	if len(p.Device.LANAddrs) != 0 {
		t.Fatalf("sign() must omit LANAddrs from proof for wire compatibility: %+v", p.Device)
	}
}
