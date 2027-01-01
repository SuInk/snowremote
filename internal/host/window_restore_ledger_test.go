package host_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

type restoreTrackingProvider struct {
	fitProvider
	mu      sync.Mutex
	windows map[uint32]protocol.WindowInfo
	resizes []windowResizeCall
	moves   []windowMoveCall
}

type windowResizeCall struct {
	id   uint32
	w, h float64
}

type windowMoveCall struct {
	id   uint32
	x, y float64
}

func newRestoreTrackingProvider(wins ...protocol.WindowInfo) *restoreTrackingProvider {
	m := make(map[uint32]protocol.WindowInfo, len(wins))
	for _, w := range wins {
		m[w.WindowID] = w
	}
	return &restoreTrackingProvider{windows: m}
}

func (p *restoreTrackingProvider) ListWindows() ([]protocol.WindowInfo, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]protocol.WindowInfo, 0, len(p.windows))
	for _, w := range p.windows {
		out = append(out, w)
	}
	return out, nil
}

func (p *restoreTrackingProvider) ResizeWindow(id uint32, w, h float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.resizes = append(p.resizes, windowResizeCall{id: id, w: w, h: h})
	if cur, ok := p.windows[id]; ok {
		cur.Bounds.Width = w
		cur.Bounds.Height = h
		p.windows[id] = cur
	}
	return nil
}

func (p *restoreTrackingProvider) MoveWindow(id uint32, x, y float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.moves = append(p.moves, windowMoveCall{id: id, x: x, y: y})
	if cur, ok := p.windows[id]; ok {
		cur.Bounds.X = x
		cur.Bounds.Y = y
		p.windows[id] = cur
	}
	return nil
}

func (p *restoreTrackingProvider) boundsOf(id uint32) protocol.Rect {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.windows[id].Bounds
}

func waitForBounds(t *testing.T, p *restoreTrackingProvider, id uint32, want protocol.Rect) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if got := p.boundsOf(id); got == want {
			return
		}
	}
	t.Fatalf("window %d bounds = %+v, want %+v", id, p.boundsOf(id), want)
}

func TestWindowRestoreLedgerCrashRecovery(t *testing.T) {
	cfgDir := t.TempDir()
	ledgerPath := filepath.Join(cfgDir, "window_restore_ledger.json")
	payload := map[string]any{
		"host_pid": 999999, // dead PID
		"windows": []map[string]any{
			{
				"window_id": 101,
				"pid":       4242,
				"app_name":  "Editor",
				"x":         120,
				"y":         80,
				"has_pos":   true,
				"width":     1280,
				"height":    820,
			},
			{
				// Recycled window ID now belonging to a different process: must not be touched.
				"window_id": 202,
				"pid":       5555,
				"app_name":  "OldApp",
				"x":         10,
				"y":         20,
				"has_pos":   true,
				"width":     1400,
				"height":    900,
			},
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ledgerPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	plat := newRestoreTrackingProvider(
		protocol.WindowInfo{
			WindowID: 101,
			PID:      4242,
			AppName:  "Editor",
			Bounds:   protocol.Rect{X: 0, Y: 0, Width: 420, Height: 800},
		},
		protocol.WindowInfo{
			WindowID: 202,
			PID:      7777,
			AppName:  "NewApp",
			Bounds:   protocol.Rect{X: 50, Y: 60, Width: 800, Height: 600},
		},
	)

	srv, err := host.NewServer(host.Config{
		ListenAddr: "127.0.0.1:0",
		ConfigDir:  cfgDir,
		FixedPIN:   "246810",
		Platform:   plat,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Shutdown() })

	want101 := protocol.Rect{X: 120, Y: 80, Width: 1280, Height: 820}
	if got := plat.boundsOf(101); got != want101 {
		t.Fatalf("crashed window 101 = %+v, want %+v", got, want101)
	}
	want202 := protocol.Rect{X: 50, Y: 60, Width: 800, Height: 600}
	if got := plat.boundsOf(202); got != want202 {
		t.Fatalf("recycled window 202 was modified: got %+v, want %+v", got, want202)
	}
	if _, err := os.Stat(ledgerPath); !os.IsNotExist(err) {
		t.Fatalf("expected ledger to be removed after recovery, stat err = %v", err)
	}
}

func TestStopSingleWindowAndSwitchStreamRestoresWindows(t *testing.T) {
	cfgDir := t.TempDir()
	orig1 := protocol.Rect{X: 100, Y: 60, Width: 1200, Height: 800}
	orig2 := protocol.Rect{X: 240, Y: 90, Width: 1100, Height: 760}
	plat := newRestoreTrackingProvider(
		protocol.WindowInfo{WindowID: 11, PID: 1001, AppName: "IDE", Bounds: orig1},
		protocol.WindowInfo{WindowID: 22, PID: 1002, AppName: "Terminal", Bounds: orig2},
	)

	srv, err := host.NewServer(host.Config{
		ListenAddr: "127.0.0.1:0",
		ConfigDir:  cfgDir,
		FixedPIN:   "246810",
		Platform:   plat,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Shutdown() })

	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()),
		PIN:      "246810",
		Store:    store,
		ForceTCP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.Close() })

	// Open both windows in split-screen and resize both for mobile.
	if err := cli.StartWindowStreamEx(11, 30, 1200, 80, false, false); err != nil {
		t.Fatal(err)
	}
	if err := cli.StartWindowStreamAlongside(22, 30, 1200, 80, false); err != nil {
		t.Fatal(err)
	}
	if err := cli.ResizeWindow(11, 460, 840); err != nil {
		t.Fatal(err)
	}
	if err := cli.ResizeWindow(22, 460, 840); err != nil {
		t.Fatal(err)
	}
	waitForBounds(t, plat, 11, protocol.Rect{X: 100, Y: 60, Width: 460, Height: 840})
	waitForBounds(t, plat, 22, protocol.Rect{X: 240, Y: 90, Width: 460, Height: 840})

	// Ledger file must exist on disk while windows are resized.
	ledgerPath := filepath.Join(cfgDir, "window_restore_ledger.json")
	if _, err := os.Stat(ledgerPath); err != nil {
		t.Fatalf("expected ledger file on disk: %v", err)
	}

	// Closing just window 11 restores window 11 immediately while leaving window 22 resized.
	if err := cli.StopOneWindowStream(11); err != nil {
		t.Fatal(err)
	}
	waitForBounds(t, plat, 11, orig1)
	if got := plat.boundsOf(22); got.Width != 460 || got.Height != 840 {
		t.Fatalf("window 22 should remain resized while still streaming, got %+v", got)
	}

	// Switching to whole-display stream (replace) restores remaining resized window 22.
	if err := cli.StartWindowStreamEx(fakeDisplay, 30, 1200, 80, false, false); err != nil {
		t.Fatal(err)
	}
	waitForBounds(t, plat, 22, orig2)
	if _, err := os.Stat(ledgerPath); !os.IsNotExist(err) {
		t.Fatalf("expected ledger file to be removed once all windows restored, err = %v", err)
	}
}

func TestShutdownRestoresDisplayImmediately(t *testing.T) {
	plat := &fitProvider{}
	srv, err := host.NewServer(host.Config{
		ListenAddr: "127.0.0.1:0",
		ConfigDir:  t.TempDir(),
		FixedPIN:   "246810",
		Platform:   plat,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}

	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()),
		PIN:      "246810",
		Store:    store,
		ForceTCP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cli.Close() })

	cli.SetDisplayFit(393, 852)
	if err := cli.StartWindowStreamEx(fakeDisplay, 30, 1200, 80, false, false); err != nil {
		t.Fatal(err)
	}
	plat.wait(t, "capture started", func() bool { return len(plat.captures) > 0 })
	plat.mu.Lock()
	capCtx := plat.captures[0]
	plat.mu.Unlock()

	if err := srv.Shutdown(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-capCtx.Done():
		if context.Cause(capCtx) != platform.ErrViewerStopped {
			t.Fatalf("shutdown stopped capture with %v, want ErrViewerStopped for immediate restore", context.Cause(capCtx))
		}
	case <-time.After(3 * time.Second):
		t.Fatal("capture still running after shutdown")
	}
}
