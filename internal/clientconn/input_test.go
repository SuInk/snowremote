package clientconn

import (
	"net"
	"testing"
)

func TestLocalControlLink(t *testing.T) {
	for _, tc := range []struct {
		ip            string
		overlay, want bool
	}{
		{"192.168.3.75", false, true},
		{"::ffff:192.168.3.75", false, true},
		{"fe80::1", false, true},
		{"10.0.0.1", true, false},
		{"100.64.0.1", false, false},
		{"fd7a:115c:a1e0::1", false, false},
		{"203.0.113.4", false, false},
	} {
		if got := localControlLink(&net.TCPAddr{IP: net.ParseIP(tc.ip)}, tc.overlay); got != tc.want {
			t.Errorf("%s overlay=%t: local control = %t, want %t", tc.ip, tc.overlay, got, tc.want)
		}
	}
}
