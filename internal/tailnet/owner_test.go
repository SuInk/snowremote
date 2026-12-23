package tailnet

import (
	"testing"

	"tailscale.com/tailcfg"
)

func TestBuiltIn(t *testing.T) {
	for _, c := range []struct {
		name, hostname string
		want           bool
	}{
		{"anyremote-iphone-2.tail1.ts.net.", "anyremote-iphone", true},
		{"my-phone.tail1.ts.net.", Hostname("Lei's iPhone"), true}, // renamed in the admin console
		{"anyremote-mac.tail1.ts.net.", "", true},                  // Tailscale gave no description
		{"leisure.tail1.ts.net.", "leisure", false},
		{"my-anyremote-pc.tail1.ts.net.", "my-anyremote-pc", false},
		{"", "", false},
	} {
		n := &tailcfg.Node{Name: c.name}
		if c.hostname != "" {
			n.Hostinfo = (&tailcfg.Hostinfo{Hostname: c.hostname}).View()
		}
		if got := builtIn(n); got != c.want {
			t.Errorf("%q, %q: %v", c.name, c.hostname, got)
		}
	}
}
