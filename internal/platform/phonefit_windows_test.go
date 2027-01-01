package platform

import (
	"runtime"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// testWindow opens a window in front of the others; the test is skipped where Windows doesn't let it.
func testWindow(t *testing.T, name string, ex, style uintptr, r fitRect) windows.HWND {
	t.Helper()
	class, _ := windows.UTF16PtrFromString("STATIC")
	title, _ := windows.UTF16PtrFromString(name)
	const visible = 0x10000000
	h, _, err := user32.NewProc("CreateWindowExW").Call(ex, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		style|visible, uintptr(r.x), uintptr(r.y), uintptr(r.w), uintptr(r.h), 0, 0, 0, 0)
	if h == 0 {
		t.Skipf("no window here: %v", err)
	}
	t.Cleanup(func() { user32.NewProc("DestroyWindow").Call(h); pump(200 * time.Millisecond) })
	user32.NewProc("SwitchToThisWindow").Call(h, 1)
	pSetForegroundWindow.Call(h)
	pump(500 * time.Millisecond)
	if fg, _, _ := pGetForegroundWindow.Call(); fg != h {
		t.Skipf("Windows keeps %q (%s) in front", windowText(windows.HWND(fg)), classOf(windows.HWND(fg)))
	}
	return windows.HWND(h)
}

// pump lets the thread's windows answer for a while.
func pump(d time.Duration) {
	var msg [64]byte
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		for {
			if ok, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0, 1); ok == 0 {
				break
			}
			user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg[0])))
		}
	}
}

// A small thing that floats over the desktop, like a meter of the network's speed, is no app to show
// in the phone's shape: the desktop is seen whole, and the thing stays where it is.
func TestFloatingThingIsNoApp(t *testing.T) {
	_, _ = NewProvider() // for real pixels on a scaled display
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mons := rawMonitors()
	if len(mons) == 0 {
		t.Skip("no display here")
	}
	display := toFit(mons[0].rect)
	if windowsOn(display) {
		t.Skip("windows are open here")
	}
	const popup, thickFrame, clipping, caption, sysMenu = 0x80000000, 0x40000, 0x6000000, 0xC00000, 0x80000
	const topmost, tool = 0x8, 0x80
	shown := func(f *phoneFit) fitRect {
		f.step(true)
		pump(300 * time.Millisecond)
		f.step(true)
		v := fitShown.Load()
		if v == nil {
			t.Fatal("nothing is shown")
		}
		return v.part
	}
	f := &phoneFit{display: winDisplayID, width: 390, height: 844}
	t.Cleanup(func() { f.putBack(); fitShown.Store(nil) })

	at := fitRect{display.right() - 200, display.y + 100, 131, 72}
	meter := testWindow(t, "", topmost|tool, popup|thickFrame|clipping, at)
	before, _, _ := frameOf(meter)
	if got := shown(f); got != display {
		t.Errorf("only the meter is there: shown %v, want all of %v", got, display)
	}
	if now, _, _ := frameOf(meter); now != before {
		t.Errorf("the meter was moved from %v to %v", before, now)
	}

	testWindow(t, "An app", 0, caption|sysMenu|thickFrame, fitRect{display.x + 20, display.y + 20, 300, 300})
	part := shown(f)
	if part.w >= display.w {
		t.Errorf("an app is in front: shown %v, want the phone's shape", part)
	}
	pSetForegroundWindow.Call(uintptr(meter))
	pump(300 * time.Millisecond)
	if fg, _, _ := pGetForegroundWindow.Call(); windows.HWND(fg) != meter {
		t.Skip("Windows doesn't put the meter in front again")
	}
	if got := shown(f); got != part {
		t.Errorf("the meter clicked over an app: shown %v, want still %v", got, part)
	}
	if now, _, _ := frameOf(meter); now != before {
		t.Errorf("the meter was moved from %v to %v, over an app", before, now)
	}
}

// A desktop widget can have an accessible title and a resize border (#79).
func TestPhoneFitLeavesTitledToolWindowAlone(t *testing.T) {
	_, _ = NewProvider()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	mons := rawMonitors()
	if len(mons) == 0 {
		t.Skip("no display here")
	}
	display := toFit(mons[0].rect)
	const tool, popup, thickFrame = 0x80, 0x80000000, 0x40000
	h := testWindow(t, "Desktop widget", tool, popup|thickFrame, fitRect{display.x + 20, display.y + 20, 300, 200})
	before, _, ok := frameOf(h)
	if !ok || windowText(h) == "" {
		t.Fatal("expected a titled window with readable bounds")
	}
	f := &phoneFit{}
	f.front(display, display, display)
	pump(300 * time.Millisecond)
	if after, _, ok := frameOf(h); !ok || after != before || f.moved[uintptr(h)] != nil {
		t.Fatalf("tool window entered phone fit: before %v, after %v", before, after)
	}
}

// A window counts as gone when it is closed or hidden, not when it is minimized.
func TestWindowGone(t *testing.T) {
	p, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h := testWindow(t, "A window", 0, 0xC00000|0x80000, fitRect{50, 50, 300, 200})
	check := func(what string, want bool) {
		t.Helper()
		pump(200 * time.Millisecond)
		if got := p.(WindowChecker).WindowGone(uint32(h)); got != want {
			t.Errorf("%s: gone %v, want %v", what, got, want)
		}
	}
	const hide, minimize, restore = 0, 6, 9
	check("open", false)
	pShowWindow.Call(uintptr(h), minimize)
	check("minimized", false)
	pShowWindow.Call(uintptr(h), hide)
	check("hidden, as in the tray", true)
	pShowWindow.Call(uintptr(h), restore)
	check("shown again", false)
	user32.NewProc("DestroyWindow").Call(uintptr(h))
	check("closed", true)
}
