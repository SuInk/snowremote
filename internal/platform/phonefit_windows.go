package platform

import (
	"log"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"anyremote/internal/protocol"
)

// 跟随手机 on Windows, which can't make a screen without a driver: the display itself turns to the
// phone's side, upright or lying (turnedScreen), and the window in front fills it. Where Windows doesn't
// turn it, the phone sees a part of the display with its own shape, and the window in front is moved
// into that; with the desktop itself in front it sees all of the display: its icons are at the edges.
// The display and the windows go back once the phone left.

var (
	pGetWindowPlacement = user32.NewProc("GetWindowPlacement")
	pSetWindowPlacement = user32.NewProc("SetWindowPlacement")
	pShowWindowAsync    = user32.NewProc("ShowWindowAsync")
	pIsZoomed           = user32.NewProc("IsZoomed")
	pGetAsyncKeyState   = user32.NewProc("GetAsyncKeyState")
)

const (
	fitEvery  = 200 * time.Millisecond
	stayCheck = 500 * time.Millisecond
	// A window that keeps making itself large is let be after so many tries.
	fitTries = 5
)

// fitShown is what targetRect gives for a display while a phone's shape is shown of it.
var fitShown atomic.Pointer[fitView]

type fitView struct {
	monitor int
	part    fitRect
}

type winPlacement struct {
	Length, Flags, ShowCmd uint32
	Min, Max               [2]int32
	Normal                 winRect
}

type fitWindow struct {
	was   winPlacement // before it was moved
	pid   uint32
	tries int
	base  fitRect // what it was last sized for
	sent  fitRect // where it was last moved
	retry fitRetry
}

type phoneFit struct {
	mu           sync.Mutex
	owner        *winStreamCtrl // the stream that shows it
	display      uint32
	width        int
	height       int
	last         time.Time
	moved        map[uintptr]*fitWindow
	goHome       *time.Timer
	restoreOnEnd bool

	turned *turnedScreen // the display that is shown whole
	vdd    *vddScreen    // optional MttVDD virtual display used instead of turning the physical screen
}

var winFit phoneFit

// begin has the display shown in a phone's shape for a stream, or changes that shape.
func (f *phoneFit) begin(owner *winStreamCtrl, display uint32, width, height int, exact bool) {
	if PhoneFitDisabled() || display == winAllDisplaysID || width <= 0 || height <= 0 {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.goHome != nil {
		f.goHome.Stop()
		f.goHome = nil
	}
	f.owner, f.display, f.width, f.height, f.restoreOnEnd = owner, display, width, height, false
	pw, ph := FitScreenSize(width, height, exact)
	if !f.useVDD(pw, ph) {
		f.turn(min(pw, ph))
	}
	f.step(true)
}

// Wait for a reconnect only when the stream ended unexpectedly or is restarting.
// end marks the stream done; deliberate exits restore now, background pauses wait 5 minutes,
// and transport drops wait briefly for a reconnect or local input.
func (f *phoneFit) end(owner *winStreamCtrl, cause error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.owner != owner {
		return
	}
	f.owner = nil
	fitShown.Store(nil)
	grace, explicit := displayGraceFor(cause)
	if explicit || f.restoreOnEnd {
		f.putBack()
		return
	}
	f.wait(grace)
}

// asIs is the start of a stream that shows a display as it is: one still turned for a phone goes back.
func (f *phoneFit) asIs() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.turned == nil && f.vdd == nil {
		return
	}
	if f.owner == nil {
		f.putBack()
	} else {
		f.restoreOnEnd = true // once that phone's stream ends, which may be a moment from now
	}
}

func (f *phoneFit) holds() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.turned != nil || f.vdd != nil
}

func (f *phoneFit) wait(grace time.Duration) {
	// Take the baseline now so input before the first tick is not lost.
	until, used := time.Now().Add(grace), lastInput()
	var again *time.Timer
	again = time.AfterFunc(stayCheck, func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.owner != nil || f.goHome != again {
			return
		}
		if lastInput() != used || time.Now().After(until) {
			f.putBack()
			return
		}
		again.Reset(stayCheck)
	})
	f.goHome = again
}

// useVDD activates and shapes the optional MttVDD virtual display so the physical screen and its
// desktop icons stay untouched. Returns false when MttVDD is not installed or cannot be activated.
func (f *phoneFit) useVDD(pw, ph int) bool {
	if f.vdd == nil {
		if !VirtualDisplayAvailable() {
			return false
		}
		if f.turned != nil {
			f.turned.undo()
			f.turned = nil
		}
		dev, wasActive, err := enableVDD()
		if err != nil {
			log.Printf("Windows 图形: 虚拟屏打不开，改用旋转主屏：%v", err)
			return false
		}
		f.vdd = &vddScreen{Dev: dev, WasActive: wasActive}
		f.rememberAll()
		f.noteState()
		log.Printf("Windows 图形: 已启用虚拟屏 %s 跟随手机", dev)
	}
	fitShown.Store(nil)
	if err := shapeVDD(f.vdd.Dev, pw, ph); err != nil {
		log.Printf("Windows 图形: 虚拟屏 %s 调分辨率失败：%v", f.vdd.Dev, err)
	}
	for _, w := range f.moved {
		w.base, w.sent, w.tries = fitRect{}, fitRect{}, 0
	}
	return true
}

// turn has the whole display follow the phone: upright or lying, as it is held, and about so many
// points across.
func (f *phoneFit) turn(points int) {
	mons := rawMonitors()
	i := monitorIndex(f.display, len(mons))
	if i < 0 {
		return
	}
	dev, display := mons[i].devName, toFit(mons[i].rect)
	if f.turned != nil && f.turned.Dev != dev {
		f.putBack()
	}
	first := f.turned == nil
	if first {
		f.turned = &turnedScreen{Dev: dev}
		f.rememberAll()
	}
	fitShown.Store(nil)
	if err := f.turned.shape(display, f.height > f.width, points); err != nil {
		log.Printf("Windows 图形: 屏幕转不了，手机只看中间一块：%v", err)
		if first {
			f.turned.undo()
			f.turned, f.moved = nil, nil
		} else {
			f.putBack()
		}
		return
	}
	f.noteState()
	for _, w := range f.moved {
		w.base, w.sent, w.tries = fitRect{}, fitRect{}, 0
	}
	if first {
		log.Printf("Windows 图形: 屏幕跟着手机转了")
	}
}

// rememberAll notes where all windows are: a display that turns moves them.
func (f *phoneFit) rememberAll() {
	for _, w := range topWindows() {
		h := windows.HWND(w)
		if v, _, _ := pIsWindowVisible.Call(w); v == 0 || f.moved[w] != nil || cloaked(h) || shellWindow(h) || desktopWindow(h) || toolWindow(h) {
			continue
		}
		f.remember(w)
	}
}

// remember notes where a window is, before it is moved; nil when Windows doesn't say.
func (f *phoneFit) remember(h uintptr) *fitWindow {
	w := &fitWindow{was: winPlacement{Length: uint32(unsafe.Sizeof(winPlacement{}))}}
	if ok, _, _ := pGetWindowPlacement.Call(h, uintptr(unsafe.Pointer(&w.was))); ok == 0 {
		return nil
	}
	pGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&w.pid)))
	if f.moved == nil {
		f.moved = map[uintptr]*fitWindow{}
	}
	f.moved[h] = w
	return w
}

// noteState persists the active display/VDD state together with all moved window placements
// so a subsequent startup can cleanly recover both screen and windows after a crash.
func (f *phoneFit) noteState() {
	var state turnedScreen
	switch {
	case f.turned != nil:
		state = *f.turned
	case f.vdd != nil:
		state = turnedScreen{Dev: f.vdd.Dev, Virtual: !f.vdd.WasActive}
	case len(f.moved) == 0:
		return
	}
	if len(f.moved) > 0 {
		state.Windows = make([]savedWinPlacement, 0, len(f.moved))
		for h, w := range f.moved {
			state.Windows = append(state.Windows, encodeWinPlacement(h, w.pid, w.was))
		}
	}
	state.note()
}

// settle puts everything back now: the app ends.
func (f *phoneFit) settle() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.owner = nil
	fitShown.Store(nil)
	f.putBack()
}

// tick keeps the window in front in the phone's part, now and then.
func (f *phoneFit) tick(owner *winStreamCtrl) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.owner == owner {
		f.step(false)
	}
}

func (f *phoneFit) step(now bool) {
	if !now && time.Since(f.last) < fitEvery {
		return
	}
	f.last = time.Now()
	const leftButton, down = 1, 0x8000
	if held, _, _ := pGetAsyncKeyState.Call(leftButton); !now && held&down != 0 {
		// A manual move or resize takes precedence even after the button
		// is released. Ordinary clicks must not cancel the pending fit.
		var info winGUIThreadInfo
		info.cbSize = uint32(unsafe.Sizeof(info))
		if ok, _, _ := pGetGUIThreadInfo.Call(0, uintptr(unsafe.Pointer(&info))); ok != 0 {
			if w := f.moved[info.hwndMoveSize]; w != nil {
				w.retry = fitRetry{}
			}
		}
		return
	}
	mons := rawMonitors()
	i := monitorIndex(f.display, len(mons))
	if i < 0 {
		fitShown.Store(nil)
		return
	}
	display, work := toFit(mons[i].rect), toFit(mons[i].work)
	if f.vdd != nil {
		for _, m := range mons {
			if m.devName == f.vdd.Dev {
				vddDisplay, vddWork := toFit(m.rect), toFit(m.work)
				fitShown.Store(&fitView{i, f.front(vddDisplay, vddDisplay, vddWork)})
				return
			}
		}
	}
	base := phoneRegion(display, f.width, f.height)
	if f.turned != nil && f.turned.Dev == mons[i].devName {
		base = display
	}
	fitShown.Store(&fitView{i, f.front(display, base, base.overlap(work))})
}

// front puts the window in front into the phone's part and returns the part, wider for a window
// that won't go as narrow.
func (f *phoneFit) front(display, base, area fitRect) fitRect {
	fg, _, _ := pGetForegroundWindow.Call()
	h := windows.HWND(fg)
	if v, _, _ := pIsIconic.Call(fg); fg != 0 && (desktopWindow(h) || v != 0) {
		return display
	}
	if fg == 0 || shellWindow(h) || cloaked(h) || toolWindow(h) {
		// The taskbar and what comes out of it leave the picture as it was, and so do small things
		// that float over everything, like a meter of the network's speed.
		if !windowsOn(display) {
			return display
		}
		if v := fitShown.Load(); v != nil && (v.part == display || v.part.contains(base)) {
			return v.part
		}
		return base
	}
	win, seen, ok := frameOf(h)
	if !ok || seen.w <= 0 || (f.vdd == nil && seen.overlap(display).w*2 < seen.w) { // on another display
		return base
	}
	const (
		gwlStyle    = ^uintptr(15) // -16
		caption     = 0xC00000
		sizable     = 0x40000
		noSize      = 0x1
		noZOrder    = 0x4
		noActivate  = 0x10
		asyncMove   = 0x4000
		moveOnly    = noSize | noZOrder | noActivate | asyncMove
		moveAndSize = noZOrder | noActivate | asyncMove
		swRestore   = 9
	)
	st, _, _ := pGetWindowLongW.Call(fg, gwlStyle)
	zoomed, _, _ := pIsZoomed.Call(fg)
	if st&caption != caption && zoomed == 0 && seen.contains(display) {
		return display // a game or a film over the whole display: it stays so
	}
	if zoomed != 0 && base == display {
		return display // it fills the display already
	}
	var pid uint32
	pGetWindowThreadProcessId.Call(fg, uintptr(unsafe.Pointer(&pid)))
	if outranks(pid) && !adminInput.up() {
		return widerRegion(base, display, seen) // Windows doesn't let it be moved
	}
	w := f.moved[fg]
	remember := func() bool {
		if w == nil {
			w = f.remember(fg)
			if w != nil {
				f.noteState()
			}
		}
		return w != nil
	}
	// Around what is seen of a window there is a border to drag that isn't.
	place := func(to fitRect, how uintptr) {
		placeWindow(fg, to.x-(seen.x-win.x), to.y-(seen.y-win.y), to.w+win.w-seen.w, to.h+win.h-seen.h, how)
	}
	if st&sizable != 0 && (w == nil || w.base != area || zoomed != 0 && w.tries < fitTries) {
		if !remember() {
			return base
		}
		if w.base != area {
			w.tries = 0
		}
		w.tries++
		if zoomed != 0 {
			showWindow(fg, swRestore) // sized once it did
			w.base = fitRect{}
			return base
		}
		w.base = area
		w.retry.begin(f.last)
		place(area, moveAndSize)
		return base
	}
	if zoomed != 0 {
		return display
	}
	if st&sizable != 0 && w != nil && w.retry.bottomGap(f.last, area, seen) {
		place(area, moveAndSize)
		return base
	}
	part := widerRegion(base, display, seen)
	// Off by a pixel or two is where the window puts itself; one that stays put isn't pushed again.
	to := putInto(fitRect{part.x, area.y, part.w, area.h}, seen)
	if off := max(to.x-seen.x, seen.x-to.x, to.y-seen.y, seen.y-to.y); off > 2 && (w == nil || w.sent != to) && remember() {
		w.sent = to
		place(to, moveOnly)
	}
	return part
}

// putBack gives the windows the places they had, the lowest first, so that their order stays.
func (f *phoneFit) putBack() {
	if f.goHome != nil {
		f.goHome.Stop()
		f.goHome = nil
	}
	turnedOK := true
	if f.turned != nil {
		turnedOK = f.turned.undo()
		f.turned = nil
		log.Printf("Windows 图形: 屏幕转回来了")
		time.Sleep(settleTurn) // or windows that follow the display would leave their places again
	}
	if len(f.moved) > 0 {
		front, _, _ := pGetForegroundWindow.Call()
		n := 0
		for _, h := range slices.Backward(topWindows()) {
			w := f.moved[h]
			if w == nil {
				continue
			}
			const async, restoreToMax, hide, normal, maximized, noActivate, minNoActive = 4, 2, 0, 1, 3, 4, 7
			to := w.was
			to.Flags |= async
			if v, _, _ := pIsWindowVisible.Call(h); v == 0 {
				to.ShowCmd = hide // closed to the tray meanwhile: shown by others, it stays blank
			} else if v, _, _ := pIsIconic.Call(h); v != 0 {
				if to.ShowCmd == maximized {
					to.Flags |= restoreToMax
				}
				to.ShowCmd = minNoActive
			} else if to.ShowCmd == normal {
				to.ShowCmd = noActivate
			}
			if setPlacement(h, &to) {
				n++
			}
		}
		f.moved = nil
		if front != 0 {
			pSetForegroundWindow.Call(front)
		}
		log.Printf("Windows 图形: 手机不看了，%d 个窗口放回原处", n)
	}
	if f.vdd != nil {
		f.vdd.undo()
		f.vdd = nil
		log.Printf("Windows 图形: 虚拟屏已关闭")
	}
	if turnedOK {
		if p := turnedNote(); p != "" {
			_ = os.Remove(p)
		}
	}
}

func toFit(r winRect) fitRect {
	return fitRect{int(r.Left), int(r.Top), int(r.Right - r.Left), int(r.Bottom - r.Top)}
}

// frameOf is a window's rectangle, and the part of it that is seen.
func frameOf(h windows.HWND) (win, seen fitRect, ok bool) {
	x, y, w, hgt, err := windowRect(h)
	if err != nil {
		return win, seen, false
	}
	win = fitRect{x, y, w, hgt}
	const extendedFrameBounds = 9
	var r winRect
	if hr, _, _ := pDwmGetWindowAttribute.Call(uintptr(h), extendedFrameBounds, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)); hr != 0 {
		return win, win, true
	}
	return win, toFit(r), true
}

// windowsOn says whether a display has windows besides the desktop and the taskbar.
func windowsOn(display fitRect) bool {
	for _, w := range topWindows() {
		h := windows.HWND(w)
		if v, _, _ := pIsWindowVisible.Call(w); v == 0 || cloaked(h) || shellWindow(h) || desktopWindow(h) {
			continue
		}
		if v, _, _ := pIsIconic.Call(w); v != 0 {
			continue
		}
		if toolWindow(h) || windowText(h) == "" {
			continue
		}
		if _, seen, ok := frameOf(h); ok && seen.w > 0 && seen.h > 0 && seen.overlap(display).w > 0 {
			return true
		}
	}
	return false
}

// toolWindow says whether a window is one that programs keep out of the taskbar and Alt+Tab, or that
// lets the mouse through, as the note that the computer is being controlled does.
func toolWindow(h windows.HWND) bool {
	const (
		gwlExStyle   = ^uintptr(19) // -20
		tool         = 0x80
		clickThrough = 0x20
	)
	ex, _, _ := pGetWindowLongW.Call(uintptr(h), gwlExStyle)
	return ex&(tool|clickThrough) != 0
}

func classOf(h windows.HWND) string {
	buf := make([]uint16, 128)
	n, _, _ := pGetClassNameW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

// desktopWindow says whether a window is the desktop, with its icons.
func desktopWindow(h windows.HWND) bool {
	c := classOf(h)
	return c == "Progman" || c == "WorkerW"
}

// shellWindow says whether a window is the taskbar or something that comes out of it.
func shellWindow(h windows.HWND) bool {
	switch classOf(h) {
	case "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "Windows.UI.Core.CoreWindow",
		"XamlExplorerHostIslandWindow", "NotifyIconOverflowWindow", "TopLevelWindowForOverflowXamlIsland",
		"MultitaskingViewFrame", "ForegroundStaging", "#32768":
		return true
	}
	return false
}

// monitorIndex is which of n monitors a display ID means; -1 for all of them, or none.
func monitorIndex(id uint32, n int) int {
	if n == 0 || id == winAllDisplaysID {
		return -1
	}
	if raw := int(id &^ protocol.DisplayStreamFlag); id != 0 && raw >= 1 && raw <= n {
		return raw - 1
	}
	return 0
}

// SettleDisplays puts the windows moved for a phone back. Mains call it last.
func SettleDisplays() { winFit.settle() }
