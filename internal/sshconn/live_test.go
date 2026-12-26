//go:build live

package sshconn_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"anyremote/internal/sshconn"
)

// TestLiveMiku connects to miku over SSH, runs a command, resizes the terminal,
// and reads server stats twice (so CPU shows a rate). Skip with -short.
//
// Run: go test ./internal/sshconn -tags live -run TestLiveMiku -v -timeout 30s
func TestLiveMiku(t *testing.T) {
	dir := t.TempDir()
	store, err := sshconn.Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	host := sshconn.Host{
		Name: "miku",
		Addr: "100.65.190.41",
		User: "miku",
		Auth: "key",
	}
	host, err = store.Save(host)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// --- Dial: first attempt gets the host fingerprint, second trusts it ---
	var trust string
	sess, err := store.Dial(ctx, host, sshconn.Options{
		Cols:     120,
		Rows:     40,
		UserKeys: true,
	})
	if unk := (*sshconn.UnknownHostError)(nil); errors.As(err, &unk) {
		t.Logf("first connect: trusting fingerprint %s", unk.Fingerprint)
		trust = unk.Fingerprint
		sess, err = store.Dial(ctx, host, sshconn.Options{
			Cols:     120,
			Rows:     40,
			UserKeys: true,
			Trust:    trust,
		})
	}
	if err != nil {
		t.Fatalf("Dial miku: %v", err)
	}
	defer sess.Close()
	t.Log("connected to miku")

	// --- Terminal I/O: run a command and read its output ---
	_, err = sess.Write([]byte("echo HELLO_FROM_TEST\n"))
	if err != nil {
		t.Fatalf("write: %v", err)
	}

	buf := make([]byte, 4096)
	deadline := time.After(5 * time.Second)
	var got strings.Builder
	for {
		select {
		case <-deadline:
			t.Fatalf("timed out waiting for HELLO_FROM_TEST, got so far: %s", got.String())
		default:
		}
		n, err := sess.Read(buf)
		if n > 0 {
			got.Write(buf[:n])
			if strings.Contains(got.String(), "HELLO_FROM_TEST") {
				t.Log("terminal I/O OK: saw HELLO_FROM_TEST")
				break
			}
			continue
		}
		if err != nil {
			t.Fatalf("read: %v (got: %s)", err, got.String())
		}
	}

	// --- Resize ---
	if err := sess.Resize(80, 24); err != nil {
		t.Fatalf("resize: %v", err)
	}
	t.Log("resize OK")

	// --- Stats: two samples so CPU has a rate ---
	s1 := sess.Stats()
	if !s1.OK {
		t.Fatalf("stats 1 failed: %s", s1.Error)
	}
	b, _ := json.MarshalIndent(s1, "", "  ")
	t.Logf("stats sample 1:\n%s", b)

	if s1.Hostname == "" {
		t.Error("stats: no hostname")
	}

	time.Sleep(1500 * time.Millisecond)

	s2 := sess.Stats()
	if !s2.OK {
		t.Fatalf("stats 2 failed: %s", s2.Error)
	}
	b, _ = json.MarshalIndent(s2, "", "  ")
	t.Logf("stats sample 2:\n%s", b)

	if !s2.Usage || s2.CPU < 0 || s2.MemUsed == 0 || s2.DiskUsed == 0 || s2.Uptime == 0 {
		t.Errorf("stats: missing for this Mac: %+v", s2)
	}

	fmt.Printf("miku: %s, %d cores, CPU %.0f%%, mem %s/%s, disk %s/%s, up %.0fs\n",
		s2.Hostname, s2.Cores, s2.CPU,
		sshconn.Bytes(float64(s2.MemUsed)), sshconn.Bytes(float64(s2.MemTotal)),
		sshconn.Bytes(float64(s2.DiskUsed)), sshconn.Bytes(float64(s2.DiskTotal)),
		s2.Uptime)
}

// TestLiveMikuReconnect cuts the connection to miku (through a relay here), keeps it away for a few
// seconds, and expects a new shell in the same terminal by itself, with the Mac's usage.
func TestLiveMikuReconnect(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var mu sync.Mutex
	var conns []net.Conn
	away := false
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			no := away
			mu.Unlock()
			up, err := net.Dial("tcp", "100.65.190.41:22")
			if no || err != nil {
				c.Close()
				continue
			}
			mu.Lock()
			conns = append(conns, c, up)
			mu.Unlock()
			go func() { _, _ = io.Copy(up, c); up.Close() }()
			go func() { _, _ = io.Copy(c, up); c.Close() }()
		}
	}()

	store, err := sshconn.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	host, err := store.Save(sshconn.Host{Addr: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, User: "miku", Auth: "key"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	states := make(chan sshconn.LinkState, 100)
	o := sshconn.Options{Cols: 120, Rows: 40, UserKeys: true}
	dial := func() (*sshconn.Link, error) {
		return store.DialLink(context.Background(), host, o, sshconn.LinkTexts{Lost: "LOST", Back: "BACK"}, func(s sshconn.LinkState) {
			t.Logf("%5.1fs %+v", time.Since(start).Seconds(), s)
			states <- s
		})
	}
	l, err := dial()
	if unk := (*sshconn.UnknownHostError)(nil); errors.As(err, &unk) {
		o.Trust = unk.Fingerprint
		l, err = dial()
	}
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var out struct {
		sync.Mutex
		strings.Builder
	}
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := l.Read(b)
			out.Lock()
			out.Write(b[:n])
			out.Unlock()
			if err != nil {
				return
			}
		}
	}()
	saw := func(s string) {
		t.Helper()
		for range 200 {
			out.Lock()
			ok := strings.Contains(out.String(), s)
			out.Unlock()
			if ok {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("no %q in %q", s, out.String())
	}
	_, _ = l.Write([]byte("echo A$((40+2))\n"))
	saw("A42")

	mu.Lock()
	away = true
	for _, c := range conns {
		c.Close()
	}
	mu.Unlock()
	time.AfterFunc(5*time.Second, func() { mu.Lock(); away = false; mu.Unlock() })
	for s := range states {
		if s.Phase == sshconn.LinkClosed {
			t.Fatalf("gave up: %+v", s)
		}
		if s.Phase == sshconn.LinkOpen {
			break
		}
	}
	saw("BACK")
	_, _ = l.Write([]byte("echo B$((40+3))\n"))
	saw("B43")
	if st := l.Stats(); !st.OK || !st.Usage || st.CPU < 0 {
		t.Fatalf("usage after: %+v", st)
	}
	_, _ = l.Write([]byte("exit\n"))
	if s := <-states; s.Phase != sshconn.LinkClosed || s.Err != nil {
		t.Fatalf("after exit: %+v", s)
	}
}
