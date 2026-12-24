package host

import (
	"net"
	"net/netip"
	"testing"
)

func TestOnLAN(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:5000": true, "[::1]:5000": true, "[fe80::1%en0]:5000": true,
		"100.101.102.103:5000": false, "[fd7a:115c:a1e0::1]:5000": false, "8.8.8.8:5000": false, "": false,
	} {
		if got := onLAN(addr); got != want {
			t.Errorf("onLAN(%q) = %v", addr, got)
		}
	}
}

// A network that an app such as ZeroTier or NetBird makes between devices counts as one this computer
// is on; Tailscale, and a VPN that only leads out, give the interface a single address.
func TestSharedWith(t *testing.T) {
	for _, c := range []struct {
		network string
		tunnel  bool
		ip      string
		want    bool
	}{
		{"192.168.1.5/24", false, "192.168.1.9", true},
		{"192.168.1.5/24", false, "192.168.2.9", false},
		{"100.64.3.1/10", false, "100.101.1.1", false},  // a carrier's network, a tailnet's address
		{"10.147.17.1/24", false, "10.147.17.20", true}, // ZeroTier
		{"10.126.126.1/24", true, "10.126.126.2", true}, // EasyTier
		{"100.92.1.1/16", true, "100.92.7.7", true},     // NetBird
		{"100.101.1.1/32", true, "100.101.1.2", false},  // Tailscale
		{"fd7a:115c:a1e0::1/48", true, "fd7a:115c:a1e0::2", false},
		{"10.8.0.2/32", true, "10.8.0.3", false},
		{"8.8.0.1/16", true, "8.8.8.8", false},
	} {
		ip, n, err := net.ParseCIDR(c.network)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip
		if got := sharedWith(n, c.tunnel, netip.MustParseAddr(c.ip)); got != c.want {
			t.Errorf("sharedWith(%s, tunnel %v, %s) = %v", c.network, c.tunnel, c.ip, got)
		}
	}
}
