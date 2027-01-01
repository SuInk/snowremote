package tailnet

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"

	"tailscale.com/ipn/ipnstate"
	"tailscale.com/types/key"
)

// A device without an address made "ips" null: the iPhone app then dropped the whole status, and went
// on waiting for a sign-in that was done.
func TestConvertLeavesOutPeersWithoutAddress(t *testing.T) {
	st := convert(&ipnstate.Status{BackendState: "Running", Peer: map[key.NodePublic]*ipnstate.PeerStatus{
		key.NewNode().Public(): {},
		key.NewNode().Public(): {HostName: "mac", TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.64.0.2")}},
	}})
	if len(st.Peers) != 1 || st.Peers[0].Name != "mac" {
		t.Fatalf("peers = %+v, want only mac", st.Peers)
	}
	if b, _ := json.Marshal(st); strings.Contains(string(b), "null") {
		t.Fatalf("null in %s", b)
	}
}

func TestNodeName(t *testing.T) {
	for _, tc := range []struct {
		state, dns, want string
	}{
		{"Running", "neko-2.example.ts.net.", "neko-2"},
		{"Running", "office", "office"},
		{"Running", "", "snowremote-neko-a3f821"},
		{"NeedsLogin", "previous.example.ts.net.", ""},
	} {
		st := convert(&ipnstate.Status{BackendState: tc.state, Self: &ipnstate.PeerStatus{
			HostName: "snowremote-neko-a3f821", DNSName: tc.dns,
		}})
		if got := st.NodeName(); got != tc.want {
			t.Errorf("%s %q: got %q, want %q", tc.state, tc.dns, got, tc.want)
		}
	}
}
