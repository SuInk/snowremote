package host_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

type sessionProvider struct {
	fitProvider
	status atomic.Pointer[platform.ScreenLockStatus]
}

func (p *sessionProvider) LockStatus() platform.ScreenLockStatus { return *p.status.Load() }
func (*sessionProvider) InputBlockedBy() string                  { return "" }

func TestWindowsSessionSnapshots(t *testing.T) {
	p := &sessionProvider{}
	p.status.Store(&platform.ScreenLockStatus{SessionDisconnected: true, ScreenLocked: true})
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: p})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	updates := make(chan protocol.HostInfo, 16)
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnSnapshot: func(s protocol.StateSnapshot) {
			select {
			case updates <- s.Host:
			default:
			}
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if !snap.Host.SessionDisconnected || !snap.Host.ScreenLocked || snap.Host.CanUnlock {
		t.Fatal("initial snapshot didn't distinguish a disconnected Windows session")
	}
	// Returning to the console can land on a lock screen. The old lock
	// bit alone didn't change, but the reason and the instructions did.
	for _, state := range []platform.ScreenLockStatus{{ScreenLocked: true}, {}, {ScreenLocked: true, SessionDisconnected: true}, {}} {
		p.status.Store(&state)
		deadline := time.After(5 * time.Second)
	wait:
		for {
			select {
			case h := <-updates:
				if h.ScreenLocked == state.ScreenLocked && h.SessionDisconnected == state.SessionDisconnected {
					break wait
				}
			case <-deadline:
				t.Fatalf("no update for %+v", state)
			}
		}
	}
}
