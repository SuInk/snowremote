package discovery

import (
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestGroupByHostKeepsEveryAddress(t *testing.T) {
	mac := &protocol.HostInfo{HostID: "mac", Hostname: "plan.local"}
	other := &protocol.HostInfo{HostID: "pc", Hostname: "pc"}
	// The system app's address first, SnowRemote's own node's last (tailnetPeerIPs order).
	ips := []string{"100.71.61.107", "100.9.9.9", "100.126.190.86"}
	found := []*protocol.HostInfo{mac, other, mac}
	noPath := func(string) (string, string) { return "", "" }

	got := groupByHost(ips, found, protocol.DefaultPort, noPath)
	if len(got) != 2 {
		t.Fatalf("want 2 computers, got %d", len(got))
	}
	m := got[0]
	if m.Host.HostID != "mac" || m.Endpoint != "100.126.190.86:24946" || len(m.Others) != 1 || m.Others[0] != "100.71.61.107:24946" {
		t.Fatalf("SnowRemote's node first, then the system one: %+v", m)
	}

	direct := func(ip string) (string, string) {
		if ip == "100.71.61.107" {
			return "direct", "1.2.3.4:41641"
		}
		return "derp", "dfw"
	}
	got = groupByHost(ips, found, protocol.DefaultPort, direct)
	if got[0].Endpoint != "100.71.61.107:24946" {
		t.Fatalf("the direct path first: %+v", got[0])
	}
}

func TestScannerKeepsLANAndTailscaleAddresses(t *testing.T) {
	s := NewScanner()
	mac := protocol.HostInfo{HostID: "mac", Hostname: "plan.local"}
	s.Upsert(DiscoveredHost{Host: mac, Endpoint: "100.126.190.86:24946", Others: []string{"100.71.61.107:24946"}, Source: "tailscale"})
	s.Upsert(DiscoveredHost{Host: mac, Endpoint: "192.168.3.75:24946", Source: "lan"})
	l := s.List()
	if len(l) != 1 {
		t.Fatalf("one computer, got %d", len(l))
	}
	all := append([]string{l[0].Endpoint}, l[0].Others...)
	want := []string{"192.168.3.75:24946", "100.126.190.86:24946", "100.71.61.107:24946"}
	if len(all) != len(want) {
		t.Fatalf("got %v, want %v", all, want)
	}
	for i := range want {
		if all[i] != want[i] {
			t.Fatalf("got %v, want %v", all, want)
		}
	}

	// Away from home: the local address isn't found again and drops; Tailscale's stay.
	s.mu.Lock()
	lan := s.bySource["mac"]["lan"]
	lan.LastSeen = lan.LastSeen.Add(-time.Minute)
	s.bySource["mac"]["lan"] = lan
	s.mu.Unlock()
	l = s.List()
	if len(l) != 1 || l[0].Endpoint != "100.126.190.86:24946" || l[0].Source != "tailscale" {
		t.Fatalf("away from home: %+v", l)
	}
}

func TestScannerSubscribeFiresImmediately(t *testing.T) {
	s := NewScanner()
	ch, unsub := s.Subscribe()
	defer unsub()
	s.Upsert(DiscoveredHost{Host: protocol.HostInfo{HostID: "h1", Hostname: "mac"}, Endpoint: "192.168.1.10:24946", Source: "lan"})
	select {
	case <-ch:
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Subscribe did not notify on Upsert")
	}
}
