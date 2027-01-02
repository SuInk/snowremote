package host

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

type pointerMac struct {
	platform.Provider // nil: only what is below is used
	mu                sync.Mutex
	png               string // empty: hidden
}

func (m *pointerMac) set(png string) { m.mu.Lock(); m.png = png; m.mu.Unlock() }

func (m *pointerMac) PointerShape() (protocol.PointerShape, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return protocol.PointerShape{PNG: []byte(m.png), Width: 10, Height: 20}, m.png != ""
}

// The phone hears of the pointer's looks once for each change, again for each new stream, and no
// more once its streams are over.
func TestWatchPointer(t *testing.T) {
	every := pointerEvery
	pointerEvery = time.Millisecond
	defer func() { pointerEvery = every }()

	mac := &pointerMac{png: "arrow"}
	c := &clientConn{ctrlOut: make(chan []byte, 16), closed: make(chan struct{}), srv: &Server{plat: mac},
		streams: map[uint32]*winStream{1: {}}}
	next := func(want string) {
		t.Helper()
		select {
		case raw := <-c.ctrlOut:
			var env protocol.Envelope
			var p protocol.PointerShape
			if json.Unmarshal(raw, &env) != nil || env.Type != protocol.MsgPointerShape || json.Unmarshal(env.Payload, &p) != nil || string(p.PNG) != want {
				t.Fatalf("sent %s, want %q", raw, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("not told of %q", want)
		}
	}
	quiet := func() {
		t.Helper()
		select {
		case raw := <-c.ctrlOut:
			t.Fatalf("sent %s", raw)
		case <-time.After(30 * time.Millisecond):
		}
	}
	watch := func() chan struct{} {
		done, turn := make(chan struct{}), c.pointers.Add(1)
		go func() { c.watchPointer(turn); close(done) }()
		return done
	}
	over := func(done chan struct{}) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("still watching")
		}
	}

	first := watch()
	next("arrow")
	quiet()
	mac.set("bar")
	next("bar")
	mac.set("") // hidden: keeps its looks
	quiet()
	mac.set("bar")
	quiet()
	second := watch()
	over(first)
	next("bar")
	quiet()
	c.streamMu.Lock()
	delete(c.streams, 1)
	c.streamMu.Unlock()
	over(second)
}

func TestHiddenPointerIsDistinctFromUnknown(t *testing.T) {
	hidden := protocol.PointerShape{Hidden: true}
	if samePointer(hidden, protocol.PointerShape{}) || !samePointer(hidden, hidden) {
		t.Fatal("a hidden cursor must be reported once, even at stream start")
	}
}
