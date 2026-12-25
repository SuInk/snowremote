package clientconn

import (
	"io"
	"net"
	"testing"
	"time"
)

// A big message that comes in slowly keeps the connection; one that stops coming, or a connection given
// up, ends it.
func TestHeardConnSlowIsNotGone(t *testing.T) {
	const wait = 200 * time.Millisecond
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	h := &heardConn{Conn: a, wait: wait}
	h.live.Store(true)
	_ = h.SetReadDeadline(time.Now().Add(wait))
	go func() {
		for range 10 { // five times as long as the wait, never silent for it
			time.Sleep(wait / 2)
			_, _ = b.Write([]byte("x"))
		}
	}()
	if _, err := io.ReadFull(h, make([]byte, 10)); err != nil {
		t.Fatalf("a slow message ended the connection: %v", err)
	}
	began := time.Now()
	if _, err := h.Read(make([]byte, 1)); err == nil {
		t.Fatal("silence didn't end the connection")
	} else if d := time.Since(began); d > 5*wait {
		t.Fatalf("silence ended it only after %v", d)
	}

	_ = h.SetReadDeadline(time.Now().Add(time.Minute))
	h.giveUp()
	if _, err := h.Read(make([]byte, 1)); err == nil {
		t.Fatal("given up, yet still read")
	}
}
