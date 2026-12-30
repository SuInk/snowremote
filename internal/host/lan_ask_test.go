package host_test

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

// A computer that takes only its account's devices lets one on the local network ask while
// SetLANAsking is on: allowed once, it comes in from then on, until that is turned off.
func TestLANAsking(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	var asked atomic.Int32
	answer := func(context.Context) bool { return true }
	srv.SetPairingApprover(func(ctx context.Context, _ host.PairingRequest) bool {
		asked.Add(1)
		return answer(ctx)
	})
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	device := func() *auth.Store {
		s, err := auth.LoadOrCreateStore(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	connect := func(s *auth.Store, ask bool) error {
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, Store: s, AskApproval: ask})
		if err == nil {
			_ = cli.Close()
		}
		return err
	}
	phone := device()

	if err := connect(phone, true); err == nil || asked.Load() != 0 {
		t.Fatalf("off: %v, asked %d", err, asked.Load())
	}
	srv.SetLANAsking(true)
	if err := connect(phone, false); err == nil || asked.Load() != 0 {
		t.Fatalf("not asking: %v, asked %d", err, asked.Load())
	}
	if err := connect(phone, true); err != nil || asked.Load() != 1 {
		t.Fatalf("allowed: %v, asked %d", err, asked.Load())
	}
	if err := connect(phone, false); err != nil || asked.Load() != 1 {
		t.Fatalf("again: %v, asked %d", err, asked.Load())
	}
	srv.SetLANAsking(false)
	if err := connect(phone, false); err == nil {
		t.Fatal("let in with asking off")
	}
	srv.SetLANAsking(true)

	// A phone that stops waiting takes its question away, and isn't held to have been refused.
	gone := make(chan struct{})
	answer = func(ctx context.Context) bool { <-ctx.Done(); close(gone); return false }
	cctx, stop := context.WithCancel(context.Background())
	_, _, err = clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, Store: device(), AskApproval: true, Context: cctx,
		OnApproval: func(string, protocol.HostInfo) { stop() }})
	if err == nil {
		t.Fatal("connected after giving up")
	}
	select {
	case <-gone:
	case <-time.After(15 * time.Second):
		t.Fatal("the question stayed up")
	}

	// A phone that cancels and immediately reconnects preempts its own stale prompt cleanly
	// instead of getting "电脑上正在确认另一台设备，请稍后再试".
	var secondAllowed atomic.Int32
	firstUp := make(chan struct{})
	firstGone := make(chan struct{})
	retryingPhone := device()
	answer = func(ctx context.Context) bool {
		if secondAllowed.Add(1) == 1 {
			close(firstUp)
			<-ctx.Done()
			close(firstGone)
			return false
		}
		return true
	}
	cctx2, stop2 := context.WithCancel(context.Background())
	firstErr := make(chan error, 1)
	go func() {
		_, _, err := clientconn.Connect(clientconn.ConnectOptions{
			Endpoint:    ep,
			Store:       retryingPhone,
			AskApproval: true,
			Context:     cctx2,
		})
		firstErr <- err
	}()
	select {
	case <-firstUp:
	case <-time.After(5 * time.Second):
		t.Fatal("first prompt never appeared")
	}
	stop2()
	// Immediately reconnect with the same device without waiting for the ping ticker.
	if err := connect(retryingPhone, true); err != nil {
		t.Fatalf("same-device immediate retry failed: %v", err)
	}
	select {
	case <-firstGone:
	case <-time.After(5 * time.Second):
		t.Fatal("first prompt was not dismissed by retry")
	}
	<-firstErr

	// One refusal quiets every unknown device for a while.
	time.Sleep(100 * time.Millisecond)
	answer = func(context.Context) bool { return false }
	var denied *clientconn.ErrPairingDenied
	if err := connect(device(), true); !errors.As(err, &denied) {
		t.Fatalf("refused: %v", err)
	}
	n := asked.Load()
	if err := connect(device(), true); !errors.As(err, &denied) || asked.Load() != n {
		t.Fatalf("another right after: %v, asked %d more", err, asked.Load()-n)
	}
}

// Only a device on the local network may ask, and with nobody answering it stays out.
func TestLANAskingStaysNarrow(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	srv.SetLANAsking(true)
	srv.SetApprovalWait(300 * time.Millisecond)
	var asked atomic.Int32
	srv.SetPairingApprover(func(ctx context.Context, _ host.PairingRequest) bool {
		asked.Add(1)
		<-ctx.Done()
		return false
	})
	phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	connect := func(ask bool) error {
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), Store: phone, AskApproval: ask})
		if err == nil {
			_ = cli.Close()
		}
		return err
	}

	srv.SetLANCheck(func(string) bool { return false })
	if err := connect(true); err == nil || asked.Load() != 0 {
		t.Fatalf("from elsewhere: %v, asked %d", err, asked.Load())
	}
	srv.SetLANCheck(func(string) bool { return true })
	var denied *clientconn.ErrPairingDenied
	if err := connect(true); !errors.As(err, &denied) || asked.Load() != 1 {
		t.Fatalf("nobody answered: %v, asked %d", err, asked.Load())
	}
	if err := connect(false); err == nil {
		t.Fatal("let in though nobody allowed it")
	}
}
