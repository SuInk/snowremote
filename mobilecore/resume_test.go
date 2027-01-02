package mobilecore

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/host"
)

func TestWasAway(t *testing.T) {
	now := time.Now()
	if wasAway(time.Time{}, now) {
		t.Error("at launch: not away")
	}
	if wasAway(now.Add(-50*time.Millisecond), now) {
		t.Error("the refresh button: not away")
	}
	if !wasAway(now.Add(-time.Minute), now) {
		t.Error("a minute in the background: away")
	}
}

// The apps retry "lost" and "network". A host disconnect, even when its first
// notice was missed and the phone tried again, must stop those retries.
func TestHostDisconnectWaitsForTap(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "24681357", Platform: &fakeMac{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	r := &recorder{}
	c, err := NewCore(t.TempDir(), "iPhone", r)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Disconnect()
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, c, ep, "24681357")
	wait := func(phase, code string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if s := r.last(); s.Phase == phase && s.ErrorCode == code {
				return
			}
		}
		t.Fatalf("want %s/%s, got %+v", phase, code, r.last())
	}
	c.Connect(ep)
	wait(PhaseConnected, "")
	srv.DisconnectClient(c.DeviceID())
	wait(PhaseFailed, ErrCodeHostDisconnected)
	c.mu.Lock()
	typingTo := c.typingTo
	c.mu.Unlock()
	if typingTo != "" {
		t.Fatal("still accepting input for the ended session")
	}
	c.Connect(ep)
	wait(PhaseFailed, ErrCodeHostDisconnected)
	c.SetAskToConnect(true)
	c.Connect(ep)
	wait(PhaseConnected, "")
}

// freezableProxy carries connections to the address to until frozen is set: from then on nothing
// gets through and nobody is told, as with a phone whose connection died in the background.
func freezableProxy(t *testing.T, to string, frozen *atomic.Bool) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	pipe := func(dst, src net.Conn) {
		buf := make([]byte, 32<<10)
		for {
			n, err := src.Read(buf)
			if frozen.Load() {
				_, _ = io.Copy(io.Discard, src)
				return
			}
			if n > 0 {
				_, _ = dst.Write(buf[:n])
			}
			if err != nil {
				_ = dst.Close()
				return
			}
		}
	}
	go func() {
		for {
			a, err := ln.Accept()
			if err != nil {
				return
			}
			b, err := net.Dial("tcp", to)
			if err != nil {
				_ = a.Close()
				continue
			}
			go pipe(a, b)
			go pipe(b, a)
		}
	}()
	return ln.Addr().String()
}

// Back from the background, a connection that still works is kept, and one that died is noticed
// within aliveWait, so that the app makes it again.
func TestResumedNoticesALostConnection(t *testing.T) {
	testLostConnection(t, false)
}

func TestNetworkChangedNoticesALostConnection(t *testing.T) {
	testLostConnection(t, true)
}

func testLostConnection(t *testing.T, networkChange bool) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "24681357", Platform: &fakeMac{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	r := &recorder{}
	c, err := NewCore(t.TempDir(), "iPhone", r)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Disconnect()
	direct := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, c, direct, "24681357")
	var frozen atomic.Bool
	c.Connect(freezableProxy(t, direct, &frozen))
	for end := time.Now().Add(10 * time.Second); r.last().Phase != PhaseConnected; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not connected: %+v", r.last())
		}
	}

	if networkChange {
		c.NetworkChanged()
	} else {
		c.resumed(true)
	}
	time.Sleep(aliveWait + 500*time.Millisecond)
	if s := r.last(); s.Phase != PhaseConnected {
		t.Fatalf("a working connection was dropped: %+v", s)
	}
	if n := r.checked(); n != 0 {
		t.Fatalf("a working connection was called in doubt %d times", n)
	}

	if !networkChange {
		c.StopDiscovery()
	}
	frozen.Store(true)
	began := time.Now()
	if networkChange {
		c.NetworkChanged()
	} else {
		c.StartDiscovery()
		defer c.StopDiscovery()
	}
	for !r.last().Checking && time.Since(began) < 5*time.Second {
		time.Sleep(10 * time.Millisecond)
	}
	if took := time.Since(began); took > quietFor+500*time.Millisecond {
		t.Fatalf("the apps were told only after %v that the computer doesn't answer", took)
	}
	for r.last().Phase == PhaseConnected && time.Since(began) < 10*time.Second {
		time.Sleep(20 * time.Millisecond)
	}
	if s := r.last(); s.Phase != PhaseFailed || s.ErrorCode != ErrCodeLost {
		t.Fatalf("state = %+v, want failed/lost", s)
	} else if s.Checking {
		t.Fatal("lost, and still being looked at")
	}
	took := time.Since(began)
	t.Logf("noticed after %v", took)
	if took > aliveWait+time.Second {
		t.Fatalf("noticed only after %v", took)
	}
}

// checked is how many times the apps were told that a connection is in doubt.
func (r *recorder) checked() (n int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.states {
		if s.Checking {
			n++
		}
	}
	return n
}

func TestWarmCandidate(t *testing.T) {
	const lan, ts, dns = "192.168.1.2:1234", "100.70.10.1:4567", "desk.home.ts.net:3456"
	for _, tc := range []struct {
		eps        []string
		hint, want string
	}{
		{[]string{lan}, ts, ""},
		{[]string{lan, ts}, "", ts},
		{[]string{lan, ts}, lan, ts},
		{[]string{lan, ts, dns}, dns, dns},
		{[]string{lan, "example.com:3456"}, "", ""},
	} {
		if got := warmCandidate(tc.eps, tc.hint); got != tc.want {
			t.Errorf("warmCandidate(%v, %q) = %q, want %q", tc.eps, tc.hint, got, tc.want)
		}
	}
}
