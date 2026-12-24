package mobilecore

import "testing"

func TestAddressEndpoint(t *testing.T) {
	for typed, want := range map[string]string{
		"10.147.17.20":          "10.147.17.20:7890",
		" 10.147.17.20:7900 ":   "10.147.17.20:7900",
		"10。147。17。20":          "10.147.17.20:7890",
		"mac.example.com":       "mac.example.com:7890",
		"http://10.1.1.2:7890/": "10.1.1.2:7890",
		"fd00::5":               "[fd00::5]:7890",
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
