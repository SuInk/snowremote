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

func TestLoginTrackerFollowsConsoleAfterRDPSwitch(t *testing.T) {
	var tracker loginTracker
	now := time.Now()
	users := map[string]string{"alice": "app", "bob": "other"}
	allowed := true
	authorized := func(sid, app string) bool { return allowed && users[sid] == app }
	check := func(label string, console uint32, sessions map[uint32]adminSession, want loginRoute) {
		t.Helper()
		got := tracker.route(now, console, sessions, users, authorized)
		if got != want {
			t.Fatalf("%s: got %+v, want %+v", label, got, want)
		}
		now = now.Add(sessionPoll)
	}
	none := loginRoute{}
	active := map[uint32]adminSession{7: {sid: "alice", rdp: true}}
	disconnected := map[uint32]adminSession{7: {sid: "alice", disconnected: true}}
	check("RDP still active", 2, active, none)
	check("enumeration failed", ^uint32(0), nil, none)
	check("token temporarily unavailable", 2, map[uint32]adminSession{}, none)
	check("console changing", ^uint32(0), disconnected, none)
	check("protocol already cleared", 2, disconnected, loginRoute{7, 2, "alice", "app"})
	check("new console", 3, disconnected, loginRoute{7, 3, "alice", "app"})
	allowed = false
	check("authorization withdrawn", 3, disconnected, none)
	allowed = true
	check("RDP reconnected", 3, active, none)
	check("signed in locally", 7, map[uint32]adminSession{7: {sid: "alice", local: true}}, none)
	check("fast user switch", 3, disconnected, none)
	check("new RDP", 2, active, none)
	check("different user reused ID", 2, map[uint32]adminSession{7: {sid: "bob", disconnected: true}}, none)
	check("old origin invalidated", 2, disconnected, none)
	check("RDP again", 2, active, none)
	now = now.Add(sessionSwitchGrace)
	check("stale after prolonged absence", 2, disconnected, none)
	check("service restarted with positive protocol", 2, map[uint32]adminSession{
		7: {sid: "alice", disconnected: true, rdp: true},
	}, loginRoute{7, 2, "alice", "app"})
	check("two eligible sources", 2, map[uint32]adminSession{
		7: disconnected[7], 8: {sid: "bob", disconnected: true, rdp: true},
	}, none)
	check("second token temporarily missing", 2, disconnected, none)
	check("second user has reconnected", 2, map[uint32]adminSession{
		7: disconnected[7], 8: {sid: "bob", rdp: true},
	}, loginRoute{7, 2, "alice", "app"})
}

func TestRepeatedRDPDisconnectDropsPreviousLoginPipes(t *testing.T) {
	var closed int
	cache := winSessionCache{leaveLogin: func() { closed++ }}
	now := time.Now()
	screen := loginDisplay{0, 0, 3840, 2160}
	poll := func(a winAttachment) winAttachment {
		now = now.Add(sessionPoll)
		return cache.current(now, func() winAttachment { return a }, func() loginDisplay { return screen }).attachment
	}
	for i := 1; i <= 2; i++ {
		if poll(winDisconnected) != winConsoleLogin || poll(winDisconnected) != winConsoleLogin || closed != i-1 {
			t.Fatalf("round %d: closed an active login helper", i)
		}
		if poll(winRDP) != winRDP || poll(winRDP) != winRDP || closed != i {
			t.Fatalf("round %d: old login pipes closed %d times", i, closed)
		}
	}
}
