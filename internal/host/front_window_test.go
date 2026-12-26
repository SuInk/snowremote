package host

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// twoWindows is a computer with two windows, one of them in front.
type twoWindows struct {
	platform.Provider // what isn't below is the real one's
	front             atomic.Uint32
}

func (m *twoWindows) ListWindows() ([]protocol.WindowInfo, error) {
	var wins []protocol.WindowInfo
	for id, app := range map[uint32]string{1: "Safari", 2: "Notes"} {
		wins = append(wins, protocol.WindowInfo{WindowID: id, AppName: app, Title: app, Focused: id == m.front.Load()})
	}
	return wins, nil
}
func (m *twoWindows) LockStatus() (st platform.ScreenLockStatus) { return st }

// Another window in front is told to the phones, once; the same one still there is not.
func TestAnotherWindowInFrontIsTold(t *testing.T) {
	every := statusEvery
	statusEvery = 20 * time.Millisecond
	defer func() { statusEvery = every }()

	s, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	mac := &twoWindows{Provider: s.plat}
	mac.front.Store(1)
	s.plat = mac
	c := &clientConn{srv: s, authed: true, ctrlOut: make(chan []byte, 16), closed: make(chan struct{})}
	s.clientsMu.Lock()
	s.clients = map[*clientConn]struct{}{c: {}}
	s.clientsMu.Unlock()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); s.watchAIStatusLoop(ctx) }()
	defer func() { cancel(); <-done }()

	for _, want := range []uint32{1, 2} {
		mac.front.Store(want)
		select {
		case raw := <-c.ctrlOut:
			if got := frontIn(t, raw); got != want {
				t.Fatalf("told that %d is in front, want %d", got, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("not told that %d is in front", want)
		}
	}
	select {
	case <-c.ctrlOut:
		t.Fatal("told again with the same window in front")
	case <-time.After(300 * time.Millisecond):
	}
}

func frontIn(t *testing.T, raw []byte) uint32 {
	t.Helper()
	var env protocol.Envelope
	var snap protocol.StateSnapshot
	if json.Unmarshal(raw, &env) != nil || env.Type != protocol.MsgStateSnapshot || json.Unmarshal(env.Payload, &snap) != nil {
		t.Fatalf("sent %.200s", raw)
	}
	for _, a := range snap.Apps {
		if id := frontWindow(a.Windows); id != 0 {
			return id
		}
	}
	return 0
}
