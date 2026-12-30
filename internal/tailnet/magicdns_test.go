package tailnet

import (
	"context"
	"net/netip"
	"testing"
)

type fakeMagicDNS struct {
	t    *testing.T
	name string
	ip   netip.Addr
}

func (f fakeMagicDNS) LookupAddr(_ context.Context, addr string) ([]string, error) {
	if addr != "100.70.1.2" {
		f.t.Fatalf("wrong reverse query %s", addr)
	}
	return []string{f.name}, nil
}

func (f fakeMagicDNS) LookupNetIP(_ context.Context, network, name string) ([]netip.Addr, error) {
	if network != "ip4" || name != "desk.home.ts.net." {
		f.t.Fatalf("unexpected query %s %s", network, name)
	}
	return []netip.Addr{f.ip}, nil
}

func TestMagicDNSLearnsConfirmedNode(t *testing.T) {
	ip := netip.MustParseAddr("100.70.1.2")
	dns := fakeMagicDNS{t, "Desk.HOME.ts.net.", ip}
	if got := magicDNSFor(t.Context(), ip, Status{}, dns); got != "desk.home.ts.net" {
		t.Fatal(got)
	}
	for _, wrong := range []string{"100.70.1.3", "127.0.0.1", "192.168.1.1", "100.100.100.100", "203.0.113.1"} {
		dns.ip = netip.MustParseAddr(wrong)
		if got := magicDNSFor(t.Context(), ip, Status{}, dns); got != "" {
			t.Fatal("unconfirmed name", got)
		}
	}
	for _, bad := range []string{"My Mac", "desk.example.com", "desk.ts.net", "0.net.ts.net.evil", "desk..ts.net", "-host.home.ts.net", "desk:7890.home.ts.net"} {
		if MagicName(bad) != "" || lookupMagicIP(t.Context(), bad, Status{}, nil).IsValid() {
			t.Fatal(bad)
		}
	}
}

func TestMagicDNSBuiltInAndIPChange(t *testing.T) {
	old := netip.MustParseAddr("100.70.1.2")
	st := Status{State: StateRunning, Peers: []Peer{{DNSName: "desk.home.ts.net", IPs: []string{old.String()}}}}
	name := magicDNSFor(t.Context(), old, st, nil)
	if name != "desk.home.ts.net" {
		t.Fatal(name)
	}
	st.Peers[0].IPs[0] = "100.70.1.8"
	if got := lookupMagicIP(t.Context(), name, st, nil); got.String() != "100.70.1.8" {
		t.Fatal(got)
	}
}
