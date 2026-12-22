package mobilecore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"anyremote/internal/host"
	"anyremote/internal/wakeup"
	"anyremote/internal/wol"
)

// listenWake catches Wake-on-LAN packets for mac sent as broadcasts on this machine, on UDP port 9.
func listenWake(t *testing.T, mac string) func() int {
	t.Helper()
	ln, err := net.ListenUDP("udp4", &net.UDPAddr{Port: 9})
	if err != nil {
		t.Skipf("port 9 not free: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	want, _ := wol.MagicPacket(mac)
	got := make(chan struct{}, 100)
	go func() {
		buf := make([]byte, 200)
		for {
			n, _, err := ln.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if bytes.Equal(buf[:n], want) {
				got <- struct{}{}
			}
		}
	}()
	return func() int {
		time.Sleep(300 * time.Millisecond)
		return len(got)
	}
}

func startRelay(t *testing.T) (*host.Server, string) {
	t.Helper()
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "24681357", Platform: &fakeMac{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); srv.Shutdown() })
	return srv, fmt.Sprintf("127.0.0.1:%d", srv.Port())
}

// 远程唤醒: the phone, not connected, has another computer that is on send the magic packets on its
// network; connected to it, it asks over the open connection; a computer can't relay for itself.
func TestWakeRelay(t *testing.T) {
	const mac = "02:11:22:33:44:55"
	count := listenWake(t, mac)
	relay, ep := startRelay(t)
	c, err := NewCore(t.TempDir(), "iPhone", nil)
	if err != nil {
		t.Fatal(err)
	}
	trustOn(t, c, ep, "24681357")
	targets := `[{"mac":"` + mac + `","broadcast":"255.255.255.255"}]`

	out, err := c.Wake("sleeping-mac", targets, "10.255.255.1:7890;"+ep)
	if err != nil {
		t.Fatal(err)
	}
	var rep wakeup.Report
	_ = json.Unmarshal([]byte(out), &rep)
	if rep.Relayed == 0 || rep.Via != relay.HostInfo().Hostname {
		t.Fatalf("not relayed: %s", out)
	}
	if n := count(); n < rep.Relayed {
		t.Fatalf("listener caught %d packets, relay says %d (and the phone %d)", n, rep.Relayed, rep.Local)
	}
	t.Logf("not connected: %s", out)

	// Connected to the relay: the open connection carries the request.
	c.Connect(ep)
	defer c.Disconnect()
	deadline := time.Now().Add(5 * time.Second)
	for c.host().HostID == "" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	out, err = c.Wake("sleeping-mac", targets, "")
	if err != nil || !strings.Contains(out, `"via"`) {
		t.Fatalf("over the connection: %s %v", out, err)
	}
	t.Logf("connected: %s", out)

	// The relay is the one to wake (it isn't asleep after all): it doesn't count.
	c.Disconnect()
	out, _ = c.Wake(relay.HostInfo().HostID, targets, ep)
	_ = json.Unmarshal([]byte(out), &rep)
	if rep.Relayed != 0 {
		t.Fatalf("the computer relayed for itself: %s", out)
	}

	if _, err := c.Wake("x", "[]", ep); err == nil {
		t.Fatal("woke with no targets")
	}
}
