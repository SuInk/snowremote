package clientconn

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/auth"
)

func TestRaceEndpointsReturnsWinnerImmediatelyAndClosesLosers(t *testing.T) {
	// Slow blackhole listener: accepts nothing until test ends (or use an unaccepted backlog=0? Better:
	// dial an unused port vs a fast listener, and also test two live listeners where one delays).
	fastLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer fastLn.Close()

	var fastAccepts atomic.Int32
	go func() {
		for {
			c, err := fastLn.Accept()
			if err != nil {
				return
			}
			fastAccepts.Add(1)
			defer c.Close()
		}
	}()

	start := time.Now()
	// 127.0.0.1:1 refuses fast, fastLn.Addr() accepts in <5ms.
	winEP, conn, _ := RaceEndpoints(context.Background(), []string{"127.0.0.1:1", fastLn.Addr().String()})
	elapsed := time.Since(start)
	if conn == nil {
		t.Fatalf("expected live pre-dialed conn, got nil (ep=%s)", winEP)
	}
	defer conn.Close()
	if winEP != fastLn.Addr().String() {
		t.Fatalf("winner = %q, want %q", winEP, fastLn.Addr().String())
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("RaceEndpoints took %v, expected <300ms", elapsed)
	}
	time.Sleep(20 * time.Millisecond)
	if got := fastAccepts.Load(); got != 1 {
		t.Fatalf("expected 1 TCP accept from RaceEndpoints, got %d", got)
	}
}

func TestConnectConsumesPreDialedConnWithoutSecondDial(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var accepts atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepts.Add(1)
			// Close immediately to terminate the HTTP upgrade; we only verify Connect didn't dial a second socket.
			_ = c.Close()
		}
	}()

	st, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	pre, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = Connect(ConnectOptions{
		Endpoint:      ln.Addr().String(),
		Store:         st,
		PreDialedConn: pre,
	})
	if got := accepts.Load(); got != 1 {
		t.Fatalf("Connect dialed %d TCP connections, want 1 (reusing PreDialedConn)", got)
	}
}
