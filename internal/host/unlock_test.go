package host_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

type mockLockableMacProvider struct {
	mu          sync.Mutex
	locked      bool
	wantPass    string
	preventSlp  bool
	unlockCalls int
}

func (m *mockLockableMacProvider) Permissions() platform.PermissionStatus {
	return platform.PermissionStatus{HasGUI: true, ScreenRecording: true, Accessibility: true}
}

func (m *mockLockableMacProvider) RequestPermissions() {}

func (m *mockLockableMacProvider) LockStatus() platform.ScreenLockStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return platform.ScreenLockStatus{
		CanUnlock:    true,
		ScreenLocked: m.locked,
		LoginUser:    "plan",
	}
}

func (m *mockLockableMacProvider) UnlockScreen(password string, verifyOnly bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unlockCalls++
	if password != m.wantPass {
		return false, errors.New("Mac 登录密码不正确，请核对当前账户（plan）密码后重试")
	}
	if !verifyOnly {
		m.locked = false
	}
	return true, nil
}

func (m *mockLockableMacProvider) SetPreventSleep(enable bool) error {
	m.mu.Lock()
	m.preventSlp = enable
	m.mu.Unlock()
	return nil
}

func (m *mockLockableMacProvider) ListWindows() ([]protocol.WindowInfo, error) {
	m.mu.Lock()
	locked := m.locked
	m.mu.Unlock()
	if locked {
		return nil, nil
	}
	return []protocol.WindowInfo{
		{
			WindowID: 42,
			PID:      1001,
			AppName:  "Antigravity",
			BundleID: "com.google.antigravity",
			Title:    "anyremote — workspace",
			Bounds:   protocol.Rect{X: 0, Y: 0, Width: 1440, Height: 900},
			Focused:  true,
		},
	}, nil
}

func (m *mockLockableMacProvider) FocusWindow(uint32) error                   { return nil }
func (m *mockLockableMacProvider) WindowThumbnail(uint32, int) ([]byte, int, int, error) {
	return nil, 0, 0, errors.New("no thumbnails")
}
func (m *mockLockableMacProvider) ResizeWindow(uint32, float64, float64) error { return nil }
func (m *mockLockableMacProvider) InjectInput(protocol.InputEvent) error      { return nil }
func (m *mockLockableMacProvider) ReadClipboard(last int64) (string, int64, bool) {
	return "", last, false
}
func (m *mockLockableMacProvider) WriteClipboard(string) error { return nil }
func (m *mockLockableMacProvider) StartWindowStream(context.Context, platform.StreamOptions, func(platform.CapturedFrame)) (platform.StreamController, error) {
	return nil, errors.New("not used in unlock test")
}
func (m *mockLockableMacProvider) Close() error { return nil }

func TestEncryptedUnlockVaultAndEndToEndAutoUnlock(t *testing.T) {
	hostDir := t.TempDir()
	clientDir := t.TempDir()

	// 1. Verify client encrypted vault never writes plaintext password to disk and survives reload
	cStore, err := auth.LoadOrCreateStore(clientDir, "")
	if err != nil {
		t.Fatalf("LoadOrCreateStore: %v", err)
	}
	secretPwd := "MyMac$ecretPass!2026"
	if err := cStore.SaveUnlockCredential("host-abc", "Plan-MacBook-Pro", secretPwd, true); err != nil {
		t.Fatalf("SaveUnlockCredential: %v", err)
	}
	rawVault, err := os.ReadFile(filepath.Join(clientDir, "unlock_vault.json"))
	if err != nil {
		t.Fatalf("read unlock_vault.json: %v", err)
	}
	if strings.Contains(string(rawVault), secretPwd) {
		t.Fatalf("SECURITY VIOLATION: plaintext password appeared in unlock_vault.json!")
	}

	reloadedStore, err := auth.LoadOrCreateStore(clientDir, "")
	if err != nil {
		t.Fatalf("reload store: %v", err)
	}
	gotPwd, autoUnlock, ok := reloadedStore.GetUnlockCredential("host-abc")
	if !ok || !autoUnlock || gotPwd != secretPwd {
		t.Fatalf("vault roundtrip mismatch: ok=%v auto=%v pwd=%q", ok, autoUnlock, gotPwd)
	}

	// 2. Start a locked Mac host and test E2EE wrong-password rejection + right-password auto-unlock + snapshot refresh
	mockPlat := &mockLockableMacProvider{
		locked:   true,
		wantPass: secretPwd,
	}
	srv, err := host.NewServer(host.Config{
		ListenAddr: "127.0.0.1:0",
		ConfigDir:  hostDir,
		FixedPIN:   "135790",
		Advertise:  false,
		Platform:   mockPlat,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Shutdown()

	unlockResCh := make(chan protocol.UnlockHostResult, 4)
	snapCh := make(chan protocol.StateSnapshot, 8)

	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()),
		PIN:      "135790",
		Store:    reloadedStore,
		ForceTCP: true,
		Callbacks: clientconn.Callbacks{
			OnUnlockResult: func(res protocol.UnlockHostResult) {
				unlockResCh <- res
			},
			OnSnapshot: func(s protocol.StateSnapshot) {
				select {
				case snapCh <- s:
				default:
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer cli.Close()

	if !snap.Host.ScreenLocked || !snap.Host.CanUnlock || snap.Host.UnlockPublicKey == "" || snap.Host.UnlockPQPublicKey == "" {
		t.Fatalf("expected locked Mac host with E2EE UnlockPublicKey and UnlockPQPublicKey, got %+v", snap.Host)
	}

	// Wrong password must fail cleanly and leave screen locked
	if err := cli.UnlockHost("wrong-password", false, false, false); err != nil {
		t.Fatalf("UnlockHost wrong-password send: %v", err)
	}
	select {
	case res := <-unlockResCh:
		if res.Success || !res.ScreenLocked || !strings.Contains(res.Message, "密码不正确") {
			t.Fatalf("unexpected result for wrong password: %+v", res)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for wrong-password UnlockHostResult")
	}

	// Saved valid password must E2EE-decrypt, unlock host, and broadcast unlocked snapshot with restored windows
	if err := cli.UnlockHost(gotPwd, false, false, false); err != nil {
		t.Fatalf("UnlockHost valid-password send: %v", err)
	}
	select {
	case res := <-unlockResCh:
		if !res.Success || res.ScreenLocked || !res.Verified {
			t.Fatalf("expected successful unlock result, got %+v", res)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for valid UnlockHostResult")
	}

	deadline := time.After(3 * time.Second)
	for {
		select {
		case s := <-snapCh:
			if !s.Host.ScreenLocked {
				foundWin := false
				for _, app := range s.Apps {
					if len(app.Windows) > 0 {
						foundWin = true
					}
				}
				if !foundWin {
					t.Fatalf("unlocked snapshot should include restored desktop windows, got %+v", s.Apps)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for unlocked StateSnapshot broadcast")
		}
	}
}

// The computer keeps the password sealed, the device only the key: the password crosses the network
// once, unlocking later sends the key, and a changed login password makes both sides forget.
func TestUnlockEscrow(t *testing.T) {
	hostDir, clientDir := t.TempDir(), t.TempDir()
	cStore, err := auth.LoadOrCreateStore(clientDir, "")
	if err != nil {
		t.Fatal(err)
	}
	mac := &mockLockableMacProvider{locked: true, wantPass: "first-pass"}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: hostDir, FixedPIN: "135790", Platform: mac})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	results := make(chan protocol.UnlockHostResult, 4)
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "135790", Store: cStore, ForceTCP: true,
		Callbacks: clientconn.Callbacks{OnUnlockResult: func(r protocol.UnlockHostResult) { results <- r }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if !snap.Host.UnlockEscrow {
		t.Fatal("host should offer unlock escrow")
	}
	next := func() protocol.UnlockHostResult {
		t.Helper()
		select {
		case r := <-results:
			return r
		case <-time.After(3 * time.Second):
			t.Fatal("no unlock result")
		}
		return protocol.UnlockHostResult{}
	}

	if err := cli.UnlockHost("first-pass", false, true, true); err != nil {
		t.Fatal(err)
	}
	if r := next(); !r.Success || r.EscrowKey != "" {
		t.Fatalf("keep: %+v (the key must not reach callbacks)", r)
	}
	key, isKey, auto, ok := cStore.GetUnlockSecret(snap.Host.HostID)
	if !ok || !isKey || !auto || key == "first-pass" {
		t.Fatalf("device keeps %q key=%v auto=%v ok=%v", key, isKey, auto, ok)
	}
	raw, _ := os.ReadFile(filepath.Join(hostDir, "unlock_escrow.json"))
	if len(raw) == 0 || strings.Contains(string(raw), "first-pass") {
		t.Fatalf("host escrow file: %q", raw)
	}

	// Locked again: unlocking sends only the key.
	mac.mu.Lock()
	mac.locked = true
	mac.mu.Unlock()
	if sent, err := cli.UnlockSaved(false); !sent || err != nil {
		t.Fatalf("UnlockSaved: %v %v", sent, err)
	}
	if r := next(); !r.Success {
		t.Fatalf("unlock with key: %+v", r)
	}

	// The login password changes: the kept one fails, and both sides forget it.
	mac.mu.Lock()
	mac.locked, mac.wantPass = true, "second-pass"
	mac.mu.Unlock()
	_, _ = cli.UnlockSaved(false)
	if r := next(); r.Success || !r.EscrowGone {
		t.Fatalf("stale escrow: %+v", r)
	}
	if _, saved := cStore.GetUnlockMeta(snap.Host.HostID); saved {
		t.Fatal("the device should forget a key the computer no longer honours")
	}
	if raw, _ := os.ReadFile(filepath.Join(hostDir, "unlock_escrow.json")); strings.Contains(string(raw), "nonce") {
		t.Fatalf("host should drop the stale password: %q", raw)
	}
}
