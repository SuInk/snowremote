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
	const wait = 2 * time.Second // ten times the pause between bytes, for a busy computer
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	h := &heardConn{Conn: a, wait: wait}
	h.live.Store(true)
	_ = h.SetReadDeadline(time.Now().Add(wait))
	go func() {
		for range 15 { // longer than the wait in all, never silent for it
			time.Sleep(wait / 10)
			_, _ = b.Write([]byte("x"))
		}
	}()
	if _, err := io.ReadFull(h, make([]byte, 15)); err != nil {
		t.Fatalf("a slow message ended the connection: %v", err)
	}
	began := time.Now()
	if _, err := h.Read(make([]byte, 1)); err == nil {
		t.Fatal("silence didn't end the connection")
	} else if d := time.Since(began); d > 3*wait {
		t.Fatalf("silence ended it only after %v", d)
	}

	_ = h.SetReadDeadline(time.Now().Add(time.Minute))
	h.giveUp()
	if _, err := h.Read(make([]byte, 1)); err == nil {
		t.Fatal("given up, yet still read")
	}
}
