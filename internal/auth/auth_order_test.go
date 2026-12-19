package auth

import "testing"

func TestTrustedPeersStableOrder(t *testing.T) {
	s := &Store{peers: map[string]TrustedPeer{
		"a": {DeviceID: "a", PairedAt: 1},
		"b": {DeviceID: "b", PairedAt: 3},
		"c": {DeviceID: "c", PairedAt: 2},
		"d": {DeviceID: "d", PairedAt: 2},
	}}
	for i := 0; i < 50; i++ {
		got := s.TrustedPeers()
		ids := ""
		for _, p := range got {
			ids += p.DeviceID
		}
		if ids != "bcda" {
			t.Fatalf("order %q, want bcda", ids)
		}
	}
}
