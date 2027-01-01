//go:build linux && !android

package platform

// Integration tests against a real X server: run them under Xvfb, e.g.
//
//	Xvfb :99 -screen 0 1280x800x24 & DISPLAY=:99 go test ./internal/platform -run X11 -v
//
// Without $DISPLAY they are skipped. A window manager is optional (with one, _NET_CLIENT_LIST and
// the EWMH requests are used; without, the root's children).

import (
	"bytes"
	"context"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"

	"anyremote/internal/protocol"
)

// testWindow is a plain red window of our own that records the input it gets.
type testWindow struct {
	c      *xgb.Conn
	win    xproto.Window
	events chan xgb.Event
}

func newTestWindow(t *testing.T, x, y, w, h int, color uint32) *testWindow {
	t.Helper()
	c, err := xgb.NewConn()
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	scr := xproto.Setup(c).DefaultScreen(c)
	win, _ := xproto.NewWindowId(c)
	mask := uint32(xproto.EventMaskKeyPress | xproto.EventMaskKeyRelease | xproto.EventMaskButtonPress |
		xproto.EventMaskButtonRelease | xproto.EventMaskPointerMotion | xproto.EventMaskStructureNotify)
	if err := xproto.CreateWindowChecked(c, scr.RootDepth, win, scr.Root, int16(x), int16(y), uint16(w), uint16(h), 0,
		xproto.WindowClassInputOutput, scr.RootVisual, xproto.CwBackPixel|xproto.CwEventMask, []uint32{color, mask}).Check(); err != nil {
		t.Fatalf("create window: %v", err)
	}
	set := func(name, typ string, format byte, data []byte, n int) {
		a, _ := xproto.InternAtom(c, false, uint16(len(name)), name).Reply()
		ty, _ := xproto.InternAtom(c, false, uint16(len(typ)), typ).Reply()
		xproto.ChangeProperty(c, xproto.PropModeReplace, win, a.Atom, ty.Atom, format, uint32(n), data)
	}
	title := "SnowRemote 测试窗口"
	set("_NET_WM_NAME", "UTF8_STRING", 8, []byte(title), len(title))
	set("WM_CLASS", "STRING", 8, []byte("artest\x00ARTest\x00"), 14)
	pid := make([]byte, 4)
	xgb.Put32(pid, uint32(os.Getpid()))
	set("_NET_WM_PID", "CARDINAL", 32, pid, 1)
	xproto.MapWindow(c, win)
	tw := &testWindow{c: c, win: win, events: make(chan xgb.Event, 1000)}
	go func() {
		for {
			ev, xerr := c.WaitForEvent()
			if ev == nil && xerr == nil {
				return
			}
			if ev != nil {
				tw.events <- ev
			}
		}
	}()
	t.Cleanup(func() { xproto.DestroyWindow(c, win); c.Close() })
	// Wait until it is on the screen (and placed, if there is a window manager).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if a, err := xproto.GetWindowAttributes(c, win).Reply(); err == nil && a.MapState == xproto.MapStateViewable {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond)
	return tw
}

// await waits for an event that ok accepts.
func (tw *testWindow) await(t *testing.T, what string, ok func(xgb.Event) bool) xgb.Event {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case ev := <-tw.events:
			if ok(ev) {
				return ev
			}
		case <-timeout:
			t.Fatalf("no %s", what)
			return nil
		}
	}
}

func x11Provider(t *testing.T) *linuxProvider {
	t.Helper()
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no $DISPLAY: run under Xvfb")
	}
	p, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	lp := p.(*linuxProvider)
	if _, err := lp.session(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lp.Close() })
	return lp
}

func findWindow(t *testing.T, p *linuxProvider, id uint32) protocol.WindowInfo {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		wins, err := p.ListWindows()
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range wins {
			if w.WindowID == id {
				return w
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("window %d not in %+v", id, wins)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestX11ListWindowsAndDisplay(t *testing.T) {
	p := x11Provider(t)
	tw := newTestWindow(t, 50, 60, 320, 200, 0xff0000)
	w := findWindow(t, p, uint32(tw.win))
	if w.Title != "SnowRemote 测试窗口" || w.AppName != "ARTest" || w.PID != os.Getpid() {
		t.Fatalf("window info = %+v", w)
	}
	if w.Bounds.Width != 320 || w.Bounds.Height != 200 {
		t.Fatalf("bounds = %+v", w.Bounds)
	}
	if w.AppPath == "" {
		t.Fatalf("app path = %q", w.AppPath)
	}
	ds, _ := p.ListDisplays()
	if len(ds) != 1 || !protocol.IsDisplayStream(ds[0].DisplayID) || ds[0].Bounds.Width < 100 {
		t.Fatalf("displays = %+v", ds)
	}
	if perm := p.Permissions(); !perm.HasGUI || !perm.ScreenRecording || !perm.Accessibility {
		t.Fatalf("permissions = %+v", perm)
	}
}

func decodeCenter(t *testing.T, data []byte) (r, g, b uint32, w, h int) {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	bd := img.Bounds()
	r, g, b, _ = img.At(bd.Dx()/2, bd.Dy()/2).RGBA()
	return r >> 8, g >> 8, b >> 8, bd.Dx(), bd.Dy()
}

func TestX11StreamAndThumbnail(t *testing.T) {
	p := x11Provider(t)
	tw := newTestWindow(t, 80, 90, 400, 300, 0xff0000)
	findWindow(t, p, uint32(tw.win))
	if err := p.FocusWindow(uint32(tw.win)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)

	data, w, h, err := p.WindowThumbnail(uint32(tw.win), 200)
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, dw, dh := decodeCenter(t, data)
	if w != 200 || h != 150 || dw != 200 || dh != 150 || r < 200 || g > 60 || b > 60 {
		t.Fatalf("thumbnail %d×%d (%d×%d) centre %d,%d,%d: want 200×150 red", w, h, dw, dh, r, g, b)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	frames := make(chan CapturedFrame, 16)
	ctrl, err := p.StartWindowStream(ctx, StreamOptions{WindowID: uint32(tw.win), MaxFPS: 20, MaxWidth: 1000, Quality: 80},
		func(f CapturedFrame) {
			select {
			case frames <- f:
			default:
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	f := <-frames
	if f.Codec != protocol.CodecJPEG || f.Width != 400 || f.Height != 300 || f.WindowID != uint32(tw.win) {
		t.Fatalf("frame %+v", f)
	}
	if r, g, _, _, _ := decodeCenter(t, f.Data); r < 200 || g > 60 {
		t.Fatalf("frame centre %d,%d: want red", r, g)
	}
	// Smaller on request.
	ctrl.Update(StreamOptions{MaxFPS: 20, MaxWidth: 100, Quality: 50})
	deadline := time.After(4 * time.Second)
	for {
		select {
		case f = <-frames:
		case <-deadline:
			t.Fatal("no frame at the new width")
		}
		if f.Width == 100 && f.Height == 75 {
			break
		}
	}

	// The whole screen.
	dctx, dcancel := context.WithCancel(context.Background())
	defer dcancel()
	dframes := make(chan CapturedFrame, 4)
	if _, err := p.StartWindowStream(dctx, StreamOptions{WindowID: x11DisplayID, MaxFPS: 5, MaxWidth: 640},
		func(f CapturedFrame) {
			select {
			case dframes <- f:
			default:
			}
		}); err != nil {
		t.Fatal(err)
	}
	df := <-dframes
	x, _ := p.session()
	if df.Width != uint32(min(640, x.width)) || df.WindowID != x11DisplayID {
		t.Fatalf("display frame %dx%d id %x", df.Width, df.Height, df.WindowID)
	}

	if _, err := p.StartWindowStream(context.Background(), StreamOptions{WindowID: 0x7ffffff}, func(CapturedFrame) {}); err == nil {
		t.Fatal("a window that doesn't exist should not stream")
	}
}

func TestX11InputMouseAndKeys(t *testing.T) {
	p := x11Provider(t)
	tw := newTestWindow(t, 100, 100, 400, 200, 0x00ff00)
	findWindow(t, p, uint32(tw.win))
	id := uint32(tw.win)

	// A click at (0.25, 0.5) of the window lands at 100,100 inside it.
	if err := p.InjectInput(protocol.InputEvent{WindowID: id, Kind: protocol.InputMouseDown, RX: 0.25, RY: 0.5}); err != nil {
		t.Fatal(err)
	}
	ev := tw.await(t, "button press", func(e xgb.Event) bool { _, ok := e.(xproto.ButtonPressEvent); return ok }).(xproto.ButtonPressEvent)
	if ev.Detail != 1 || ev.EventX != 100 || ev.EventY != 100 {
		t.Fatalf("press: button %d at %d,%d; want 1 at 100,100", ev.Detail, ev.EventX, ev.EventY)
	}
	_ = p.InjectInput(protocol.InputEvent{WindowID: id, Kind: protocol.InputMouseUp, RX: 0.25, RY: 0.5})
	tw.await(t, "button release", func(e xgb.Event) bool { _, ok := e.(xproto.ButtonReleaseEvent); return ok })

	// Right button, then a drag.
	_ = p.InjectInput(protocol.InputEvent{WindowID: id, Kind: protocol.InputMouseDown, RX: 0.5, RY: 0.5, Button: 1})
	if e := tw.await(t, "right press", func(e xgb.Event) bool { _, ok := e.(xproto.ButtonPressEvent); return ok }).(xproto.ButtonPressEvent); e.Detail != 3 {
		t.Fatalf("right button = %d", e.Detail)
	}
	_ = p.InjectInput(protocol.InputEvent{WindowID: id, Kind: protocol.InputMouseUp, RX: 0.5, RY: 0.5, Button: 1})
	_ = p.InjectInput(protocol.InputEvent{WindowID: id, Kind: protocol.InputMouseDrag, RX: 0.75, RY: 0.25})
	if e := tw.await(t, "motion", func(e xgb.Event) bool {
		m, ok := e.(xproto.MotionNotifyEvent)
		return ok && m.EventX == 300
	}).(xproto.MotionNotifyEvent); e.EventY != 50 {
		t.Fatalf("drag to %d,%d", e.EventX, e.EventY)
	}

	// Scrolling down 100 pixels: two clicks of button 5.
	_ = p.InjectInput(protocol.InputEvent{WindowID: id, Kind: protocol.InputMouseScroll, RX: 0.5, RY: 0.5, DeltaY: -100})
	for i := 0; i < 2; i++ {
		if e := tw.await(t, "wheel", func(e xgb.Event) bool { _, ok := e.(xproto.ButtonPressEvent); return ok }).(xproto.ButtonPressEvent); e.Detail != 5 {
			t.Fatalf("wheel button = %d, want 5", e.Detail)
		}
	}

	// A key with a modifier: cmd+k is Control+k here.
	x, _ := p.session()
	x.keyMu.Lock()
	x.loadKeymap()
	kcK, _, _ := x.lookup('k')
	kcCtrl, _, _ := x.lookup(xkControlL)
	x.keyMu.Unlock()
	if err := p.InjectInput(protocol.InputEvent{WindowID: id, Kind: protocol.InputKeyShortcut, Key: "k", Modifiers: []string{"cmd"}}); err != nil {
		t.Fatal(err)
	}
	if e := tw.await(t, "ctrl", func(e xgb.Event) bool { _, ok := e.(xproto.KeyPressEvent); return ok }).(xproto.KeyPressEvent); e.Detail != kcCtrl {
		t.Fatalf("first key %d, want Control %d", e.Detail, kcCtrl)
	}
	e := tw.await(t, "k", func(e xgb.Event) bool { _, ok := e.(xproto.KeyPressEvent); return ok }).(xproto.KeyPressEvent)
	if e.Detail != kcK || e.State&xproto.ModMaskControl == 0 {
		t.Fatalf("key %d state %#x, want k %d with Control", e.Detail, e.State, kcK)
	}

	// Text, Chinese included: each character arrives as one key press. The Chinese one comes on a
	// keycode lent for the moment, which is empty again afterwards.
	if err := p.InjectInput(protocol.InputEvent{WindowID: id, Kind: protocol.InputIMEText, Text: "a中"}); err != nil {
		t.Fatal(err)
	}
	var presses []xproto.Keycode
	for len(presses) < 2 {
		e := tw.await(t, "typed key", func(e xgb.Event) bool { _, ok := e.(xproto.KeyPressEvent); return ok }).(xproto.KeyPressEvent)
		presses = append(presses, e.Detail)
	}
	x.keyMu.Lock()
	x.keymapDirty.Store(true)
	x.loadKeymap()
	kcA, _, _ := x.lookup('a')
	_, _, stillMapped := x.lookup(0x01004e2d)
	spares := x.spareKeycodes()
	x.keyMu.Unlock()
	if presses[0] != kcA {
		t.Fatalf("typed %v, want a (%d) first", presses, kcA)
	}
	if stillMapped {
		t.Fatal("中 is still on the keyboard map after typing")
	}
	found := false
	for _, s := range spares {
		found = found || s == presses[1]
	}
	if !found {
		t.Fatalf("中 came on keycode %d, not a spare one (%v)", presses[1], spares)
	}

	// The whole screen as the target: a click at its centre.
	if err := p.InjectInput(protocol.InputEvent{WindowID: x11DisplayID, Kind: protocol.InputMouseMove, RX: 0.5, RY: 0.5}); err != nil {
		t.Fatal(err)
	}
	ptr, _ := xproto.QueryPointer(x.c, x.root).Reply()
	if int(ptr.RootX) != x.width/2 || int(ptr.RootY) != x.height/2 {
		t.Fatalf("pointer at %d,%d, want the screen's centre", ptr.RootX, ptr.RootY)
	}
}

func TestX11Clipboard(t *testing.T) {
	a := x11Provider(t)
	b, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	_, last, _ := a.ReadClipboard(-1)
	text := "SnowRemote 剪贴板 ✓"
	if err := b.WriteClipboard(text); err != nil {
		t.Fatal(err)
	}
	// b put it there itself: it doesn't report it back.
	_, bl, _ := b.ReadClipboard(-1)
	time.Sleep(100 * time.Millisecond)
	if got, _, changed := b.ReadClipboard(bl); changed {
		t.Fatalf("own write reported as a change: %q", got)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		got, cur, changed := a.ReadClipboard(last)
		if changed && got == text {
			last = cur
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("clipboard = %q (changed %v), want %q", got, changed, text)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got, _, changed := a.ReadClipboard(last); changed {
		t.Fatalf("no new change, yet got %q", got)
	}
	if err := a.WriteClipboard(strings.Repeat("x", x11ClipMax+1)); err == nil {
		t.Fatal("too much text should be refused")
	}
}

// The pointer over a window that has its own is that one, not the screen's.
func TestX11PointerShape(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no $DISPLAY")
	}
	p, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	tw := newTestWindow(t, 100, 100, 300, 200, 0xff0000)
	font, _ := xproto.NewFontId(tw.c)
	bar, _ := xproto.NewCursorId(tw.c)
	const xcXterm = 152 // the bar over text, in X's own cursor font
	if err := xproto.OpenFontChecked(tw.c, font, 6, "cursor").Check(); err != nil {
		t.Skipf("no cursor font: %v", err)
	}
	xproto.CreateGlyphCursor(tw.c, bar, font, font, xcXterm, xcXterm+1, 0, 0, 0, 0xffff, 0xffff, 0xffff)
	if err := xproto.ChangeWindowAttributesChecked(tw.c, tw.win, xproto.CwCursor, []uint32{uint32(bar)}).Check(); err != nil {
		t.Fatal(err)
	}
	root := xproto.Setup(tw.c).DefaultScreen(tw.c).Root
	at := func(x, y int16) protocol.PointerShape {
		t.Helper()
		if err := xproto.WarpPointerChecked(tw.c, 0, root, 0, 0, 0, 0, x, y).Check(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		s, _ := p.(PointerShaper).PointerShape()
		return s
	}
	out, in := at(700, 500), at(250, 200)
	if len(in.PNG) == 0 || in.Width <= 0 || in.HotX > in.Width || in.HotY > in.Height {
		t.Fatalf("over the window: %+v", in)
	}
	if bytes.Equal(in.PNG, out.PNG) {
		t.Error("the pointer looks the same over the window")
	}
}

func TestX11ResizeWindow(t *testing.T) {
	p := x11Provider(t)
	tw := newTestWindow(t, 10, 10, 300, 200, 0x0000ff)
	findWindow(t, p, uint32(tw.win))
	if err := p.ResizeWindow(uint32(tw.win), 500, 350); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		w := findWindow(t, p, uint32(tw.win))
		if w.Bounds.Width == 500 && w.Bounds.Height == 350 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("bounds after resize = %+v", w.Bounds)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Only run on a disposable X server with a window manager. Never switch a
// developer's desktops just because DISPLAY is set during go test.
func TestX11VirtualDesktops(t *testing.T) {
	if os.Getenv("SNOWREMOTE_TEST_X11_DESKTOPS") != "1" {
		t.Skip("requires an isolated X server with multiple desktops")
	}
	p := x11Provider(t)
	x, err := p.session()
	if err != nil {
		t.Fatal(err)
	}
	await := func(name string, read func() int, want int) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for got := read(); got != want; got = read() {
			if time.Now().After(deadline) {
				t.Fatalf("%s = %d, want %d", name, got, want)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	await("desktop count", p.SpaceCount, 4)
	await("initial desktop", p.CurrentSpace, 1)
	for _, index := range []int{0, 5} {
		if err := p.SwitchSpaceTo(index); err == nil {
			t.Fatalf("accepted invalid desktop %d", index)
		}
	}
	if err := p.SwitchSpaceTo(3); err != nil {
		t.Fatal(err)
	}
	await("direct switch", p.CurrentSpace, 3)
	for _, way := range []int{-1, 1} {
		want := p.CurrentSpace() + way
		if err := p.SwitchSpace(way); err != nil {
			t.Fatal(err)
		}
		await("relative switch", p.CurrentSpace, want)
	}
	showing := func() int {
		if v := x.prop32(x.root, "_NET_SHOWING_DESKTOP"); len(v) > 0 {
			return int(v[0])
		}
		return -1
	}
	for _, want := range []int{1, 0} {
		if err := p.SwitchSpace(0); err != nil {
			t.Fatal(err)
		}
		await("show desktop", showing, want)
	}
}

func TestX11NoDisplay(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	t.Setenv("PATH", t.TempDir())
	p, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	if p.Permissions().HasGUI {
		t.Fatal("Wayland: no GUI")
	}
	if wins, _ := p.ListWindows(); len(wins) != 0 {
		t.Fatal("no windows without X11")
	}
	_, err = p.StartWindowStream(context.Background(), StreamOptions{WindowID: 1}, func(CapturedFrame) {})
	if err == nil || !strings.Contains(err.Error(), "Wayland 屏幕采集不可用") {
		t.Fatalf("stream error = %v", err)
	}
}
