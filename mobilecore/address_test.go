package mobilecore

import (
	"testing"

	"anyremote/internal/protocol"
)

func TestSystemTailnetEndpoint(t *testing.T) {
	for _, tc := range []struct {
		id    string
		port  int
		addrs []string
		want  string
	}{
		{"pc", 24946, []string{"192.168.1.9", "100.101.2.3", "100.101.2.4"}, "100.101.2.3:24946"},
		{"pc", 7890, []string{"100.64.0.1"}, "100.64.0.1:7890"},
		{"pc", 42020, []string{"100.127.255.254"}, "100.127.255.254:42020"},
		{"pc", 24946, []string{"100.63.255.255", "100.128.0.1", "100.100.100.100", "pc.ts.net", "100.64.1.2:80", "127.0.0.1"}, ""},
		{"", 24946, []string{"100.64.0.1"}, ""},
		{"pc", 0, []string{"100.64.0.1"}, ""},
		{"pc", 65536, []string{"100.64.0.1"}, ""},
	} {
		h := protocol.HostInfo{HostID: tc.id, Port: tc.port, Addresses: tc.addrs}
		if got := systemTailnetEndpoint(h); got != tc.want {
			t.Errorf("id %q, port %d, addresses %v: got %q, want %q", tc.id, tc.port, tc.addrs, got, tc.want)
		}
	}
}

func TestAddressEndpoint(t *testing.T) {
	for typed, want := range map[string]string{
		"10.147.17.20":          "10.147.17.20:24946",
		" 10.147.17.20:7900 ":   "10.147.17.20:7900",
		"10。147。17。20":          "10.147.17.20:24946",
		"mac.example.com":       "mac.example.com:24946",
		"http://10.1.1.2:7890/": "10.1.1.2:7890",
		"fd00::5":               "[fd00::5]:24946",
		"[fd00::5]:7900":        "[fd00::5]:7900",
		"":                      "",
		"10.147.17":             "",
		"10.147.17.999":         "",
		"10.1.1.1:99999":        "",
		"我的电脑":                  "",
		"a,b":                   "",
	} {
		if got := AddressEndpoint(typed); got != want {
			t.Errorf("AddressEndpoint(%q) = %q, want %q", typed, got, want)
		}
	}
}
