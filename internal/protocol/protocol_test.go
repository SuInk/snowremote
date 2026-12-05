package protocol

import (
	"strings"
	"testing"
)

func TestSafeICEServersKeepsOnlyICE(t *testing.T) {
	in := []ICEServer{
		{URLs: []string{"stun:gw:3478", "turn:gw:3478?transport=udp", "http://169.254.169.254/", "file:///etc/passwd"}, Username: "u", Credential: "p"},
		{URLs: []string{"javascript:alert(1)"}},
		{URLs: []string{"TURNS:gw:5349"}},
		{URLs: []string{"stun:" + strings.Repeat("a", 300)}},
		{URLs: []string{"stun:b"}, Username: strings.Repeat("u", 300)},
	}
	got := SafeICEServers(in)
	if len(got) != 2 || len(got[0].URLs) != 2 || got[0].Username != "u" || got[1].URLs[0] != "TURNS:gw:5349" {
		t.Fatalf("got %+v", got)
	}
	var many []ICEServer
	for i := 0; i < 10; i++ {
		many = append(many, ICEServer{URLs: []string{"stun:a", "stun:b", "stun:c", "stun:d", "stun:e"}})
	}
	got = SafeICEServers(many)
	if len(got) != 4 || len(got[0].URLs) != 4 {
		t.Fatalf("limits: %d servers, %d urls", len(got), len(got[0].URLs))
	}
}
