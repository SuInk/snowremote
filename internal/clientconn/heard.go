package clientconn

import (
	"net"
	"sync/atomic"
	"time"
)

// heardConn is the client's connection. Once signed in (live), anything that arrives moves the read
// deadline on, not only a whole message: over a slow relay one picture takes longer than
// clientReadTimeout, and the answers to the pings wait behind it, while the computer is right there.
type heardConn struct {
	net.Conn
	wait  time.Duration // how long nothing at all may arrive
	live  atomic.Bool
	ended atomic.Bool // the connection was given up: what still arrives doesn't bring it back
	bytes atomic.Int64
}

func (h *heardConn) Read(b []byte) (int, error) {
	n, err := h.Conn.Read(b)
	if n > 0 {
		h.bytes.Add(int64(n))
		if h.live.Load() && !h.ended.Load() {
			_ = h.Conn.SetReadDeadline(time.Now().Add(h.wait))
			if h.ended.Load() { // given up meanwhile
				_ = h.Conn.SetReadDeadline(time.Now())
			}
		}
	}
	return n, err
}

// giveUp ends a Read under way and every later one.
func (h *heardConn) giveUp() {
	h.ended.Store(true)
	_ = h.Conn.SetReadDeadline(time.Now())
}
