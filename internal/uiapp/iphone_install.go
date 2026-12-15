package uiapp

import (
	"fmt"
	"net"
	"sort"
	"strings"

	"anyremote/internal/protocol"
)

// Pairing links: the host shows a QR code of
//
//	anyremote://pair?host=192.168.8.27:7890,100.71.2.3:7890&id=<HostID>&name=<Hostname>&code=7KQXM29F&relay=wss://relay.example.dev
//
// which the iPhone's own Camera recognizes and opens in AnyRemote, so pairing needs no camera
// permission in the app. The gateway token is never in the code: reaching a host through
// /r/<HostID> needs none, only the pairing code, which is one-time and expires.
// The older anyremote://connect?host=…&pin=… form is still accepted.

// HandleOpenURL handles anyremote:// deep links: sign-in callbacks. A link to a computer by its address
// (the old pairing links) is ignored: only the account's computers are connected to.
func (a *App) HandleOpenURL(rawURL string) {
	if p := oauthCallback(rawURL); p != "" {
		a.runUI(func() { a.finishCodeFlow(p, rawURL) })
		return
	}
	if isEmailLink(rawURL) {
		a.runUI(a.openEmailSignIn)
		return
	}
}

// localAddresses are this computer's addresses for the account's devices, same-network ones first.
func (a *App) localAddresses() []string {
	if a.localHost == nil {
		return nil
	}
	var out []string
	for _, ip := range a.localHost.HostInfo().Addresses {
		if ip == "" || strings.HasPrefix(ip, "127.") || strings.Contains(ip, ":") {
			continue
		}
		out = append(out, fmt.Sprintf("%s:%d", ip, protocol.DefaultPort))
	}
	sort.SliceStable(out, func(i, j int) bool { return !isTailscaleEndpoint(out[i]) && isTailscaleEndpoint(out[j]) })
	return out
}

// isTailscaleEndpoint reports whether host:port is in Tailscale's CGNAT range, 100.64.0.0/10.
func isTailscaleEndpoint(ep string) bool {
	h, _, err := net.SplitHostPort(ep)
	if err != nil {
		h = ep
	}
	ip := net.ParseIP(h).To4()
	return ip != nil && ip[0] == 100 && ip[1]&0xC0 == 64
}
