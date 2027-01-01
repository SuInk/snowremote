package uiapp

import (
	"slices"
	"testing"

	"anyremote/internal/devicegroup"
	"anyremote/internal/tailnet"
)

func TestTailnetPhoneIdentity(t *testing.T) {
	a := newTestApp(t)
	a.members = []devicegroup.Device{{ID: "local-id", Name: "My Phone", Platform: "ios"}}
	peers := []tailnet.Peer{
		{NodeID: "first", Name: tailnet.Hostname("Old Name", "local-id"), OS: "iOS", Online: true},
		{NodeID: "second", Name: tailnet.Hostname("My Phone", "other-id"), OS: "android", IPs: []string{"100.64.0.2"}},
		{NodeID: "current", Name: tailnet.Hostname("Renamed", "other-id"), OS: "android", IPs: []string{"100.64.0.3"}, Online: true},
	}
	phones := a.phonesWithPeers(peers)
	if len(phones) != 2 || phones[0].id != "ts:current" || !phones[0].on || phones[1].id != "local-id" || phones[1].name != "My Phone" {
		t.Fatalf("unexpected phones: %+v", phones)
	}
	if a.phoneChat(phones[0]).id != "" {
		t.Fatal("network listing became a trusted destination")
	}
	peers[2].IPs[0] = "100.64.0.4"
	slices.Reverse(peers)
	phones = a.phonesWithPeers(peers)
	if len(phones) != 2 || phones[0].id != "ts:current" || !slices.Equal(phoneAddrs(phones[0]), []string{"100.64.0.4"}) {
		t.Fatalf("changed identity or stale address: %+v", phones)
	}
}
