package uiapp

import "testing"

func TestTailscaleAddr(t *testing.T) {
	for ep, want := range map[string]bool{
		"100.101.102.103:7890":      true,
		"ws://100.64.0.1:7890/ws":   true,
		"100.127.255.1":             true,
		"100.128.0.1:7890":          false, // past 100.64.0.0/10
		"192.168.1.20:7890":         false,
		"ws://192.168.1.20:7890/ws": false,
		"":                          false,
	} {
		if got := tailscaleAddr(ep); got != want {
			t.Errorf("tailscaleAddr(%q) = %v, want %v", ep, got, want)
		}
	}
}
