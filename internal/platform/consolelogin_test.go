package platform

import (
	"testing"
	"time"
)

func TestConsoleLoginRoute(t *testing.T) {
	rdp := loginCandidate{7, "alice", "app", true}
	for _, tc := range []struct {
		name       string
		console    uint32
		candidates []loginCandidate
		want       loginRoute
	}{
		{"one RDP source", 2, []loginCandidate{rdp}, loginRoute{7, 2, "alice", "app"}},
		{"service session", 0, []loginCandidate{rdp}, loginRoute{}},
		{"console changing", ^uint32(0), []loginCandidate{rdp}, loginRoute{}},
		{"console already attached", 7, []loginCandidate{rdp}, loginRoute{}},
		{"fast user switch", 2, []loginCandidate{{7, "alice", "app", false}}, loginRoute{}},
		{"missing app", 2, []loginCandidate{{7, "alice", "", true}}, loginRoute{}},
		{"two users", 2, []loginCandidate{rdp, {8, "bob", "app2", true}}, loginRoute{}},
		{"two sessions of same user", 2, []loginCandidate{rdp, {8, "alice", "app", true}}, loginRoute{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := chooseLoginRoute(tc.console, tc.candidates); got != tc.want {
				t.Fatalf("route %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestConsoleLoginHandoff(t *testing.T) {
	var cache winSessionCache
	now := time.Now()
	primary := loginDisplay{0, 0, 1920, 1080}
	resized := loginDisplay{0, 0, 1280, 720}
	none := loginDisplay{}
	for i, step := range []struct {
		state      winAttachment
		screen     loginDisplay
		want       winAttachment
		generation uint64
	}{
		{winRDP, none, winRDP, 1},
		{winDisconnected, none, winDisconnected, 2}, // no helper yet
		{winDisconnected, loginDisplay{0, 0, 1 << 16, 1}, winDisconnected, 2},
		{winDisconnected, primary, winConsoleLogin, 3},
		{winDisconnected, primary, winConsoleLogin, 3},
		{winDisconnected, resized, winConsoleLogin, 4},
		{winUnknown, primary, winDisconnected, 5}, // WTS cannot confirm source
		{winDisconnected, primary, winConsoleLogin, 6},
		{winDisconnected, none, winDisconnected, 7}, // unauthorized or occupied console
		{winDisconnected, primary, winConsoleLogin, 8},
		{winLocal, primary, winLocal, 9}, // Windows resumed the original session
		{winRDP, primary, winRDP, 10},
	} {
		got := cache.current(now, func() winAttachment { return step.state }, func() loginDisplay {
			if step.state != winDisconnected {
				t.Fatal("queried console outside disconnected session")
			}
			return step.screen
		})
		if got.attachment != step.want || got.generation != step.generation ||
			(got.login.valid() != (step.want == winConsoleLogin)) {
			t.Fatalf("step %d: %+v", i, got)
		}
		now = now.Add(sessionPoll)
	}
}
