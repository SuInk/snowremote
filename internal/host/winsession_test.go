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

func (p *sessionProvider) ListDisplays() ([]protocol.DisplayInfo, error) {
	displays, err := p.fitProvider.ListDisplays()
	if p.LockStatus().Secure {
		displays[0].Name = "Windows 登录"
	}
	return displays, err
}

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
	updates := make(chan protocol.StateSnapshot, 16)
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnSnapshot: func(s protocol.StateSnapshot) {
			select {
			case updates <- s:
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
	for _, state := range []platform.ScreenLockStatus{
		{ScreenLocked: true}, {}, {ScreenLocked: true, SessionDisconnected: true},
		{Secure: true, SessionGeneration: 1}, // the user can interact with Winlogon
		{SessionGeneration: 2},               // same lock flags, different display after sign-in
	} {
		p.status.Store(&state)
		deadline := time.After(5 * time.Second)
	wait:
		for {
			select {
			case update := <-updates:
				h := update.Host
				if h.ScreenLocked == state.ScreenLocked && h.SessionDisconnected == state.SessionDisconnected &&
					len(update.Displays) == 1 && (update.Displays[0].Name == "Windows 登录") == state.Secure {
					if h.CanUnlock {
						t.Fatal("interactive sign-in must not enable the password RPC")
					}
					break wait
				}
			case <-deadline:
				t.Fatalf("no update for %+v", state)
			}
		}
	}
}

type rejectingWindows struct {
	fitProvider
	blocked atomic.Bool
	calls   atomic.Int32
}

func (p *rejectingWindows) InputBlockedBy() string {
	if p.blocked.Load() {
		return "Studio"
	}
	return ""
}

func (p *rejectingWindows) InjectInput(ev protocol.InputEvent) error {
	p.calls.Add(1)
	p.blocked.Store(true)
	return platform.ErrInputBlocked
}

func TestWindowsInputReminders(t *testing.T) {
	p := &rejectingWindows{}
	var reminders atomic.Int32
	srv, err := host.NewServer(host.Config{
		ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: p,
		OnInputBlocked: func() { reminders.Add(1) },
	})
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
	var by atomic.Value
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnSnapshot: func(s protocol.StateSnapshot) { by.Store(s.Host.InputBlockedBy) }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	wait := func(want string, n int32) {
		t.Helper()
		for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if by.Load() == want && p.calls.Load() == n && reminders.Load() == 1 {
				return
			}
		}
		t.Fatalf("blocked %v calls %d reminders %d", by.Load(), p.calls.Load(), reminders.Load())
	}
	if err := cli.SendInput(protocol.InputEvent{Kind: protocol.InputMouseDown, WindowID: 7}); err != nil {
		t.Fatal(err)
	}
	wait("Studio", 1)
	if srv.HostInfo().InputBlockedBy != "" {
		t.Fatal("window leaked to discovery")
	}
	p.blocked.Store(false)
	wait("", 1)
	if err := cli.SendInput(protocol.InputEvent{Kind: protocol.InputIMEText, WindowID: 7, Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	wait("Studio", 2)
	p.blocked.Store(false)
	wait("", 2)
}
