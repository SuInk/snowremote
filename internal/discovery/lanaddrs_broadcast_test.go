package discovery

import (
	"net"
	"net/netip"
	"testing"
)

func TestIsVirtualOrTunnelInterfaceByFlags(t *testing.T) {
	tun := net.Interface{Name: "custom0", Flags: net.FlagUp | net.FlagPointToPoint}
	if !isVirtualOrTunnelInterface(tun) {
		t.Fatal("expected point-to-point TUN interface to be treated as virtual regardless of name")
	}
	wifi := net.Interface{Name: "wlp2s0", Flags: net.FlagUp | net.FlagBroadcast | net.FlagMulticast}
	if isVirtualOrTunnelInterface(wifi) {
		t.Fatal("expected broadcast Wi-Fi interface to be treated as physical")
	}
}

func TestPrefixBroadcastIPv4(t *testing.T) {
	b, ok := prefixBroadcastIPv4(netip.MustParsePrefix("192.168.0.106/24"))
	if !ok || b.String() != "192.168.0.255" {
		t.Fatalf("got (%v, %v), want 192.168.0.255", b, ok)
	}
	b, ok = prefixBroadcastIPv4(netip.MustParsePrefix("10.1.2.3/16"))
	if !ok || b.String() != "10.1.255.255" {
		t.Fatalf("got (%v, %v), want 10.1.255.255", b, ok)
	}
	if _, ok := prefixBroadcastIPv4(netip.MustParsePrefix("192.168.0.1/32")); ok {
		t.Fatal("expected /32 not to produce a directed broadcast")
	}
}
