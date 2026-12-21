package host

import "testing"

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
