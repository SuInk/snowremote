package tailnet

import (
	"strings"
	"testing"

	"tailscale.com/tailcfg"
)

func TestBuiltIn(t *testing.T) {
	for _, c := range []struct {
		name, hostname string
		want           bool
	}{
		{"snowremote-iphone-1234567890.tail1.ts.net.", "", true},
		{"pc.tail1.ts.net.", "anyremote-old", true},
		{"anyremote-iphone-2.tail1.ts.net.", "anyremote-iphone", true},
		{"my-phone.tail1.ts.net.", Hostname("Lei's iPhone", "sample"), true}, // renamed in the admin console
		{"anyremote-mac.tail1.ts.net.", "", true},                            // Tailscale gave no description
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

func TestDeviceHostname(t *testing.T) {
	id := "0123456789abcdef"
	tag := DeviceTag(id)
	if len(tag) != 10 || strings.Contains(Hostname("iPhone", id), id) {
		t.Fatal("expected a short device tag")
	}
	for name, want := range map[string]string{"Lee's Phone.local.": "lees-phone", "中文": "device", strings.Repeat("a", 39) + "-bc": strings.Repeat("a", 39)} {
		got := Hostname(name, id)
		if got != "snowremote-"+want+"-"+tag || len(got) > 63 || got == Hostname(name, "other") {
			t.Errorf("unexpected hostname %q", got)
		}
	}
}
