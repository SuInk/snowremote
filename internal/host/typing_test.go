package host

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

func TestTypedOnceAndInOrder(t *testing.T) {
	h := &typistHere{ahead: map[uint64]protocol.InputEvent{}}
	var got string
	take := func(seq, from uint64) uint64 {
		return h.take(protocol.InputEvent{Seq: seq, From: from, Text: fmt.Sprint(seq)}, func(ev protocol.InputEvent) { got += ev.Text })
	}
	for _, c := range []struct{ seq, from, done uint64 }{
		{1, 1, 1}, {1, 1, 1}, // twice
		{3, 2, 1}, {4, 2, 1}, {2, 2, 4}, // one late
		{3, 3, 4},
		{7, 5, 4}, {8, 6, 5}, {8, 7, 8}, // 5 and 6 given up
	} {
		if done := take(c.seq, c.from); done != c.done {
			t.Fatalf("after %d: done %d, want %d (%q)", c.seq, done, c.done, got)
		}
	}
	if got != "123478" {
		t.Fatalf("typed %q", got)
	}
	// This app started anew: it knows nothing of what came before.
	h = &typistHere{ahead: map[uint64]protocol.InputEvent{}}
	got = ""
	if done := take(900, 900); done != 900 || got != "900" {
		t.Fatalf("done %d, typed %q", done, got)
	}
}

type typeRecorder struct {
	platform.Provider // the real one, but for typing
	mu                sync.Mutex
	text              strings.Builder
}

func (r *typeRecorder) InjectInput(ev protocol.InputEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.text.WriteString(ev.Text)
	return nil
}

func (r *typeRecorder) got() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.text.String()
}

// Typing goes on while the line is cut again and again: every letter arrives, once and in order.
func TestTypingSurvivesACutLine(t *testing.T) {
	real, err := platform.NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	rec := &typeRecorder{Provider: real}
	srv, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "135790", Platform: rec})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	proxy := startImpairedProxy(t, fmt.Sprintf("127.0.0.1:%d", srv.Port()), 40*time.Millisecond, 256*1024)
	defer proxy.close()
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var cli *clientconn.Client
	hostID := srv.HostID()
	lost := make(chan struct{}, 10)
	connect := func() {
		c, _, err := clientconn.Connect(clientconn.ConnectOptions{
			Endpoint: proxy.ln.Addr().String(), PIN: "135790", Store: store, ForceTCP: true,
			Callbacks: clientconn.Callbacks{OnDisconnect: func(error) {
				mu.Lock()
				cli = nil
				mu.Unlock()
				lost <- struct{}{}
			}},
		})
		if err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		cli = c
		mu.Unlock()
	}
	connect()
	var want strings.Builder
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 300 {
			ev := protocol.InputEvent{Kind: protocol.InputIMEText, Text: fmt.Sprintf("%d,", i)}
			want.WriteString(ev.Text)
			mu.Lock()
			c := cli
			mu.Unlock()
			if c != nil {
				_ = c.SendInput(ev)
			} else {
				clientconn.TypeLater(hostID, ev)
			}
			time.Sleep(time.Duration(5+rand.Intn(10)) * time.Millisecond)
		}
	}()
	for range 3 {
		time.Sleep(500 * time.Millisecond)
		proxy.severActiveConnections()
		select {
		case <-lost:
		case <-time.After(5 * time.Second):
			t.Fatal("the cut wasn't noticed")
		}
		time.Sleep(150 * time.Millisecond)
		connect()
	}
	<-done
	for deadline := time.Now().Add(10 * time.Second); rec.got() != want.String(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("typed\n%s\nwant\n%s", rec.got(), want.String())
		}
	}
	time.Sleep(1500 * time.Millisecond) // nothing comes twice
	if rec.got() != want.String() {
		t.Fatal("something was typed again")
	}
}
