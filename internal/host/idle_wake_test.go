package host

import (
	"context"
	"testing"
	"time"
)

func TestWaitAuthedWakesOnClientAuth(t *testing.T) {
	s := &Server{
		clients:    make(map[*clientConn]struct{}),
		authedWake: make(chan struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan bool, 1)
	go func() {
		done <- s.waitAuthed(ctx)
	}()

	select {
	case <-done:
		t.Fatal("waitAuthed returned before any client authenticated")
	case <-time.After(30 * time.Millisecond):
	}

	c := &clientConn{authed: true}
	s.clientsMu.Lock()
	s.clients[c] = struct{}{}
	s.notifyAuthedLocked()
	s.clientsMu.Unlock()

	select {
	case ok := <-done:
		if !ok {
			t.Fatal("waitAuthed returned false after client authenticated")
		}
	case <-time.After(time.Second):
		t.Fatal("waitAuthed did not wake when client authenticated")
	}
}

func TestHoldWindowWakeEventDriven(t *testing.T) {
	s := &Server{holdWake: make(chan struct{})}
	until, wake := s.windowHoldState(42)
	if !until.IsZero() {
		t.Fatalf("expected zero hold before holdWindow, got %v", until)
	}
	s.holdWindow(42, 200*time.Millisecond)
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("holdWindow did not signal holdWake")
	}
	until, _ = s.windowHoldState(42)
	if time.Until(until) <= 0 {
		t.Fatal("expected active hold after holdWindow")
	}
}
