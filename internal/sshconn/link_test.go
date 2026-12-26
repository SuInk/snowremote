package sshconn

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"
)

func fastLinks(t *testing.T) {
	was := linkDelays
	linkDelays = []time.Duration{20 * time.Millisecond}
	t.Cleanup(func() { linkDelays = was })
}

func dialLink(t *testing.T, srv *testServer) (*Link, chan LinkState) {
	t.Helper()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h, err := st.Save(Host{Addr: srv.Addr, Port: srv.Port, User: "me", Auth: "password"})
	if err != nil {
		t.Fatal(err)
	}
	states := make(chan LinkState, 100)
	open := func(trust string) (*Link, error) {
		return st.DialLink(context.Background(), h, Options{Password: "pw", Trust: trust, Cols: 80, Rows: 24},
			LinkTexts{Lost: "LOST", Back: "BACK"}, func(s LinkState) { states <- s })
	}
	_, err = open("")
	var unknown *UnknownHostError
	if !errors.As(err, &unknown) {
		t.Fatalf("first: %v", err)
	}
	l, err := open(unknown.Fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, states
}

func nextState(t *testing.T, states chan LinkState) LinkState {
	t.Helper()
	select {
	case s := <-states:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("no state")
		return LinkState{}
	}
}

// A dropped connection comes back in the same terminal, at the size it has by then.
func TestLinkReconnects(t *testing.T) {
	fastLinks(t)
	srv := startServer(t, "pw", nil)
	l, states := dialLink(t, srv)
	readUntil(t, l, "welcome")
	for range 2 { // and again after that
		srv.Drop()
		readUntil(t, l, "LOST")
		_ = l.Resize(101, 41)
		readUntil(t, l, "BACK")
		readUntil(t, l, "welcome")
		if s := nextState(t, states); s.Phase != LinkReconnecting || s.Attempt < 1 {
			t.Fatalf("state %+v", s)
		}
		if s := nextState(t, states); s.Phase != LinkOpen {
			t.Fatalf("state %+v", s)
		}
		if _, err := l.Write([]byte("hello")); err != nil {
			t.Fatal(err)
		}
		readUntil(t, l, "HELLO")
	}
	if n := srv.Served(); n != 3 {
		t.Fatalf("%d connections", n)
	}
}

// Leaving the shell ends the terminal; nothing dials again.
func TestLinkExitEnds(t *testing.T) {
	fastLinks(t)
	srv := startServer(t, "pw", nil)
	l, states := dialLink(t, srv)
	readUntil(t, l, "welcome")
	_, _ = l.Write([]byte("exit\n"))
	_, _ = io.Copy(io.Discard, l)
	if s := nextState(t, states); s.Phase != LinkClosed || s.Err != nil {
		t.Fatalf("state %+v", s)
	}
	if n := srv.Served(); n != 1 {
		t.Fatalf("%d connections", n)
	}
	if _, err := l.Write([]byte("x")); err == nil {
		t.Fatal("wrote to an ended terminal")
	}
}

// A refused password stops the tries at once, saying so.
func TestLinkStopsWhenRefused(t *testing.T) {
	fastLinks(t)
	srv := startServer(t, "pw", nil)
	l, states := dialLink(t, srv)
	go func() { _, _ = io.Copy(io.Discard, l) }()
	srv.SetPassword("other")
	srv.Drop()
	nextState(t, states)
	if s := nextState(t, states); s.Phase != LinkClosed || !errors.Is(s.Err, ErrAuth) {
		t.Fatalf("state %+v", s)
	}
}

// A server that stays away is given up on, with why.
func TestLinkGivesUp(t *testing.T) {
	fastLinks(t)
	srv := startServer(t, "pw", nil)
	l, states := dialLink(t, srv)
	go func() { _, _ = io.Copy(io.Discard, l) }()
	srv.Close()
	srv.Drop()
	var tries []int
	for {
		s := nextState(t, states)
		if s.Phase == LinkClosed {
			if s.Err == nil {
				t.Fatal("no reason")
			}
			break
		}
		tries = append(tries, s.Attempt)
	}
	if len(tries) != linkTries || !slices.IsSorted(tries) {
		t.Fatalf("tries %v", tries)
	}
}

// Wake tries at once rather than after the pause; Close stops the trying.
func TestLinkWakeAndClose(t *testing.T) {
	was := linkDelays
	linkDelays = []time.Duration{time.Hour}
	t.Cleanup(func() { linkDelays = was })
	srv := startServer(t, "pw", nil)
	l, states := dialLink(t, srv)
	go func() { _, _ = io.Copy(io.Discard, l) }()
	srv.Drop()
	nextState(t, states)
	l.Wake()
	if s := nextState(t, states); s.Phase != LinkOpen {
		t.Fatalf("state %+v", s)
	}
	l.Wake() // a connection that answers stays
	time.Sleep(50 * time.Millisecond)
	if n := srv.Served(); n != 2 {
		t.Fatalf("%d connections", n)
	}
	srv.Drop()
	nextState(t, states)
	l.Close()
	if s := nextState(t, states); s.Phase != LinkClosed || s.Err != nil {
		t.Fatalf("state %+v", s)
	}
	<-l.Done()
}
