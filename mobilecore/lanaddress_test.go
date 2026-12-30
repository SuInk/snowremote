package mobilecore

import (
	"context"
	"fmt"
	"net"
	"testing"
	"time"

	"anyremote/internal/devicegroup"
	"anyremote/internal/host"
)

// A failed Tailscale route can fall back to a local address.
func TestLANAddress(t *testing.T) {
	const ts, lan = "100.64.0.9:7890", "192.168.1.9:7890"
	for _, tc := range []struct {
		refusedAt string
		cands     []string
		endpoint  string
		want      string
	}{
		{"", []string{ts, lan}, ts, lan},
		{lan, nil, ts, lan}, // after the try over the phone's own Tailscale
		{"", []string{lan, ts}, lan, ""},
		{"", []string{ts}, ts, ""},
		{"", []string{ts, "[fd7a:115c:a1e0::1]:7890", "relay.example.com:443"}, ts, ""},
	} {
		if got := lanAddress(tc.refusedAt, tc.cands, tc.endpoint); got != tc.want {
			t.Errorf("lanAddress(%q, %v, %q) = %q, want %q", tc.refusedAt, tc.cands, tc.endpoint, got, tc.want)
		}
	}
}

// A phone already paired with the local host can connect on the LAN
// after another route refuses it, without requesting click-to-allow.
func TestPairedPhoneRetriesLocalAddress(t *testing.T) {
	var home string
	ifs, _ := net.InterfaceAddrs()
	for _, a := range ifs {
		if n, ok := a.(*net.IPNet); ok && onLocal(net.JoinHostPort(n.IP.String(), "1")) && n.IP.To4() != nil {
			home = n.IP.String()
			break
		}
	}
	if home == "" {
		t.Skip("on no local network")
	}
	start := func(asking bool) *host.Server {
		srv, err := host.NewServer(host.Config{ListenAddr: "0.0.0.0:0", ConfigDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if err := srv.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { srv.Shutdown() })
		srv.SetAccess(true, false)
		srv.SetAccountOnly(true)
		srv.SetLANAsking(asking)
		srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool {
			t.Error("current phone requested legacy approval")
			return false
		})
		return srv
	}
	away, local := start(false), start(true)
	r := &recorder{}
	c, err := NewCore(t.TempDir(), "iPhone", r)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Disconnect()
	id := c.store.Identity()
	local.SetGroup(devicegroup.State{Connected: true, Devices: []devicegroup.Device{
		{ID: id.DeviceID, Key: id.PublicKeyBase64()},
	}}, nil)
	c.SetAskToConnect(true)
	seq, ctx := c.begin()
	ep := fmt.Sprintf("%s:%d", home, local.Port())
	go c.dial(ctx, seq, fmt.Sprintf("127.0.0.1:%d", away.Port()), []string{ep}, "", "", nil, false)
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if p := r.last().Phase; p == PhaseConnected || p == PhaseFailed {
			break
		}
	}
	if s := r.last(); s.Phase != PhaseConnected || s.Endpoint != ep {
		t.Fatalf("failed to connect at %s: %+v", ep, s)
	}
}
