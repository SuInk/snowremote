package mobilecore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// fakeMac is a computer with one window that streams numbered pictures and records input.
type fakeMac struct {
	mu     sync.Mutex
	inputs []protocol.InputEvent
}

func (m *fakeMac) Permissions() platform.PermissionStatus {
	return platform.PermissionStatus{HasGUI: true, ScreenRecording: true, Accessibility: true}
}
func (m *fakeMac) RequestPermissions()                     {}
func (m *fakeMac) LockStatus() platform.ScreenLockStatus   { return platform.ScreenLockStatus{} }
func (m *fakeMac) UnlockScreen(string, bool) (bool, error) { return false, nil }
func (m *fakeMac) SetPreventSleep(bool) error              { return nil }
func (m *fakeMac) ListWindows() ([]protocol.WindowInfo, error) {
	return []protocol.WindowInfo{{WindowID: 42, PID: 4, AppName: "Editor", BundleID: "dev.example.editor",
		Title: "main.go", Bounds: protocol.Rect{Width: 1200, Height: 800}}}, nil
}
func (m *fakeMac) FocusWindow(uint32) error                    { return nil }
func (m *fakeMac) ResizeWindow(uint32, float64, float64) error { return nil }
func (m *fakeMac) InjectInput(ev protocol.InputEvent) error {
	m.mu.Lock()
	m.inputs = append(m.inputs, ev)
	m.mu.Unlock()
	return nil
}
func (m *fakeMac) WindowThumbnail(uint32, int) ([]byte, int, int, error) {
	return nil, 0, 0, fmt.Errorf("none")
}
func (m *fakeMac) ReadClipboard(last int64) (string, int64, bool) { return "", last, false }
func (m *fakeMac) WriteClipboard(string) error                    { return nil }
func (m *fakeMac) Close() error                                   { return nil }

type fakeStream struct{}

func (fakeStream) Update(platform.StreamOptions) {}

func (m *fakeMac) StartWindowStream(ctx context.Context, o platform.StreamOptions, onFrame func(platform.CapturedFrame)) (platform.StreamController, error) {
	go func() {
		for seq := uint64(1); ; seq++ {
			select {
			case <-ctx.Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
			onFrame(platform.CapturedFrame{Seq: seq, WindowID: o.WindowID, Width: 600, Height: 400,
				Codec: protocol.CodecJPEG, Data: []byte(fmt.Sprintf("jpeg-%d", seq))})
		}
	}()
	return fakeStream{}, nil
}

type frameRecorder struct {
	mu     sync.Mutex
	frames []string
	slow   time.Duration
}

func (f *frameRecorder) OnFrame(windowID int64, codec, width, height int, seq int64, data []byte) {
	time.Sleep(f.slow)
	f.mu.Lock()
	f.frames = append(f.frames, fmt.Sprintf("%d %dx%d %s", codec, width, height, data))
	f.mu.Unlock()
}

func (f *frameRecorder) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.frames)
}

func TestStreamFramesAndInput(t *testing.T) {
	mac := &fakeMac{}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "13572468", Platform: mac})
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
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, c, ep, "13572468")
	c.Connect(ep)
	deadline := time.Now().Add(10 * time.Second)
	for r.last().Phase != PhaseConnected && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if s := r.last(); s.Phase != PhaseConnected {
		t.Fatalf("not connected: %+v", s)
	}

	// Connecting, foregrounding and opening chat can request the same snapshot.
	c.RequestClipboard()
	c.mu.Lock()
	firstPull := c.clipPullAt
	c.mu.Unlock()
	c.RequestClipboard()
	c.mu.Lock()
	merged := !firstPull.IsZero() && firstPull == c.clipPullAt
	c.clipPullAt = firstPull.Add(-time.Second)
	c.mu.Unlock()
	c.RequestClipboard()
	c.mu.Lock()
	resumed := c.clipPullAt.After(firstPull)
	c.mu.Unlock()
	if !merged || !resumed {
		t.Fatalf("clipboard pulls: merged=%t resumed=%t", merged, resumed)
	}

	// A slow sink still gets pictures, the newest ones, without the connection backing up.
	sink := &frameRecorder{slow: 60 * time.Millisecond}
	c.SetFrameSink(sink)
	c.StartStream(42, 30, 1280, 70, false)
	for sink.count() < 5 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if sink.count() < 5 {
		t.Fatalf("got %d pictures", sink.count())
	}
	sink.mu.Lock()
	first := sink.frames[0]
	sink.mu.Unlock()
	if first[:10] != "1 600x400 " {
		t.Fatalf("picture = %q", first)
	}

	ev, _ := json.Marshal(protocol.InputEvent{WindowID: 42, Kind: protocol.InputMouseDown, RX: 0.25, RY: 0.5, ClickCount: 1})
	c.SendInput(string(ev))
	for time.Now().Before(deadline) {
		mac.mu.Lock()
		n := len(mac.inputs)
		mac.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mac.mu.Lock()
	defer mac.mu.Unlock()
	if len(mac.inputs) == 0 || mac.inputs[0].Kind != protocol.InputMouseDown || mac.inputs[0].RX != 0.25 {
		t.Fatalf("inputs = %+v", mac.inputs)
	}

	c.StopStream()
	c.SetFrameSink(nil)
	c.Disconnect()
}

type termRecorder struct {
	mu     sync.Mutex
	out    []byte
	closed bool
}

func (t *termRecorder) OnOutput(data []byte) {
	t.mu.Lock()
	t.out = append(t.out, data...)
	t.mu.Unlock()
}

func (t *termRecorder) OnClosed() {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
}

func (t *termRecorder) has(s string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return bytes.Contains(t.out, []byte(s))
}

func TestTerminalRoundTrip(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "24680135", Platform: &fakeMac{}})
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
	snaps := make(chan protocol.StateSnapshot, 16)
	r.onSnapshot = func(s protocol.StateSnapshot) { snaps <- s }
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, c, ep, "24680135")
	c.Connect(ep)
	deadline := time.Now().Add(15 * time.Second)
	for r.last().Phase != PhaseConnected && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}

	c.CreateTerminal("shell", "测试终端", 80, 24)
	session := ""
	for session == "" && time.Now().Before(deadline) {
		select {
		case s := <-snaps:
			for _, ts := range s.Sessions {
				if ts.Title == "测试终端" {
					session = ts.SessionID
				}
			}
		case <-time.After(100 * time.Millisecond):
			c.RefreshState()
		}
	}
	if session == "" {
		t.Fatal("the new terminal never showed up in a snapshot")
	}

	out := &termRecorder{}
	if err := c.OpenTerminal(session, 80, 24, out); err != nil {
		t.Fatal(err)
	}
	c.TerminalResize(100, 30)
	c.TerminalWrite([]byte("echo hi-$((6*7))\n"))
	for !out.has("hi-42") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !out.has("hi-42") {
		out.mu.Lock()
		t.Fatalf("no output from the shell: %q", out.out)
	}
	c.CloseTerminal()
	for time.Now().Before(deadline) {
		out.mu.Lock()
		closed := out.closed
		out.mu.Unlock()
		if closed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	c.KillTerminal(session)
	c.Disconnect()
}

// lockedMac is a Mac whose screen locks, unlocking with one password.
type lockedMac struct {
	fakeMac
	lmu    sync.Mutex
	locked bool
	pass   string
	tries  int
}

func (m *lockedMac) LockStatus() platform.ScreenLockStatus {
	m.lmu.Lock()
	defer m.lmu.Unlock()
	return platform.ScreenLockStatus{CanUnlock: true, ScreenLocked: m.locked, LoginUser: "plan"}
}

func (m *lockedMac) UnlockScreen(password string, verifyOnly bool) (bool, error) {
	m.lmu.Lock()
	defer m.lmu.Unlock()
	m.tries++
	if password != m.pass {
		return false, fmt.Errorf("密码不正确")
	}
	if !verifyOnly {
		m.locked = false
	}
	return true, nil
}

func (m *lockedMac) lock() {
	m.lmu.Lock()
	m.locked = true
	m.lmu.Unlock()
}

func (m *lockedMac) isLocked() bool {
	m.lmu.Lock()
	defer m.lmu.Unlock()
	return m.locked
}

func TestUnlockManualAndAuto(t *testing.T) {
	mac := &lockedMac{locked: true, pass: "correct horse"}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "97531246", Platform: mac})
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
	unlocks := make(chan UnlockEvent, 16)
	r.onUnlock = func(e UnlockEvent) { unlocks <- e }
	c, err := NewCore(t.TempDir(), "iPhone", r)
	if err != nil {
		t.Fatal(err)
	}
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, c, ep, "97531246")
	c.Connect(ep)
	deadline := time.Now().Add(15 * time.Second)
	for r.last().Phase != PhaseConnected && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	var us UnlockSettings
	_ = json.Unmarshal([]byte(c.UnlockSettingsJSON()), &us)
	if !us.CanUnlock || us.Saved {
		t.Fatalf("settings = %+v, want can unlock, nothing saved", us)
	}

	result := func() UnlockEvent {
		t.Helper()
		for {
			select {
			case e := <-unlocks:
				if e.Phase != "working" {
					return e
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no unlock result")
			}
		}
	}

	// A wrong password, to be saved with auto-unlock: it fails, and nothing is kept.
	if err := c.Unlock("wrong", true, true); err != nil {
		t.Fatal(err)
	}
	if e := result(); e.Phase != "failed" || !e.WrongPassword {
		t.Fatalf("wrong password: %+v", e)
	}
	_ = json.Unmarshal([]byte(c.UnlockSettingsJSON()), &us)
	if us.Saved {
		t.Fatalf("after a wrong password: %+v, want nothing saved", us)
	}

	// The right one unlocks.
	if err := c.Unlock("correct horse", true, true); err != nil {
		t.Fatal(err)
	}
	if e := result(); e.Phase != "done" || mac.isLocked() {
		t.Fatalf("right password: %+v locked=%v", e, mac.isLocked())
	}
	// The computer keeps the password; the phone keeps only the key to it.
	h := c.host()
	if secret, isKey, auto, ok := c.store.GetUnlockSecret(h.HostID); !ok || !isKey || !auto || secret == "correct horse" {
		t.Fatalf("phone keeps %q key=%v auto=%v ok=%v, want only an escrow key", secret, isKey, auto, ok)
	}

	// Locked again: the saved password goes on its own.
	mac.lock()
	c.RefreshState()
	if e := result(); e.Phase != "done" || !e.Automatic || mac.isLocked() {
		t.Fatalf("auto unlock: %+v locked=%v", e, mac.isLocked())
	}
	c.Disconnect()
}

type captureDenied struct{ fakeMac }

func (*captureDenied) StartWindowStream(context.Context, platform.StreamOptions, func(platform.CapturedFrame)) (platform.StreamController, error) {
	return nil, fmt.Errorf("screen recording denied")
}

type streamNotices struct {
	recorder
	notices chan string
}

func (r *streamNotices) OnEvent(kind, payload string) {
	r.recorder.OnEvent(kind, payload)
	if kind == EventNotice {
		r.notices <- payload
	}
}

func TestConnectedPhoneSeesCaptureFailure(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "13572468", Platform: &captureDenied{}})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	r := &streamNotices{notices: make(chan string, 1)}
	c, err := NewCore(t.TempDir(), "iPhone", r)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Disconnect()
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, c, ep, "13572468")
	c.Connect(ep)
	for end := time.Now().Add(5 * time.Second); r.last().Phase != PhaseConnected; {
		if time.Now().After(end) {
			t.Fatalf("did not connect: %+v", r.last())
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.StartStream(42, 30, 1280, 70, false)
	select {
	case raw := <-r.notices:
		var notice map[string]string
		if json.Unmarshal([]byte(raw), &notice) != nil || notice["code"] != "stream_start_failed" || notice["message"] != "screen recording denied" || r.last().Phase != PhaseConnected {
			t.Fatalf("unexpected notice or connection state: %s, %s", raw, r.last().Phase)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no capture failure shown to the phone")
	}
}
