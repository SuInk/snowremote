//go:build windows

package platform

// The Windows host's screen, in pure Go over user32/gdi32 (golang.org/x/sys/windows), so it builds
// with CGO_ENABLED=0. Windows come from EnumWindows, pictures from PrintWindow (a window, even when
// covered) or BitBlt of the screen (the whole desktop), or both from the graphics card where it has
// them (screentap_windows.go), as H.264 or JPEG, input from SendInput (text as
// Unicode key events), the clipboard as CF_UNICODETEXT.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"image/jpeg"
	"log"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"anyremote/internal/protocol"
)

// winDisplayID is the whole virtual desktop as a display.
const winDisplayID = protocol.DisplayStreamFlag | 1

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	pEnumWindows                   = user32.NewProc("EnumWindows")
	pIsWindowVisible               = user32.NewProc("IsWindowVisible")
	pIsWindow                      = user32.NewProc("IsWindow")
	pPostMessage                   = user32.NewProc("PostMessageW")
	pIsIconic                      = user32.NewProc("IsIconic")
	pGetWindowTextW                = user32.NewProc("GetWindowTextW")
	pGetWindowTextLengthW          = user32.NewProc("GetWindowTextLengthW")
	pGetWindowThreadProcessId      = user32.NewProc("GetWindowThreadProcessId")
	pGetWindowRect                 = user32.NewProc("GetWindowRect")
	pGetWindow                     = user32.NewProc("GetWindow")
	pGetWindowLongW                = user32.NewProc("GetWindowLongW")
	pGetClassNameW                 = user32.NewProc("GetClassNameW")
	pGetGUIThreadInfo              = user32.NewProc("GetGUIThreadInfo")
	pGetForegroundWindow           = user32.NewProc("GetForegroundWindow")
	pSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	pShowWindow                    = user32.NewProc("ShowWindow")
	pSetWindowPos                  = user32.NewProc("SetWindowPos")
	pSendInput                     = user32.NewProc("SendInput")
	pSetCursorPos                  = user32.NewProc("SetCursorPos")
	pGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	pGetDpiForWindow               = user32.NewProc("GetDpiForWindow") // Windows 10 1607
	pGetDC                         = user32.NewProc("GetDC")
	pReleaseDC                     = user32.NewProc("ReleaseDC")
	pPrintWindow                   = user32.NewProc("PrintWindow")
	pOpenClipboard                 = user32.NewProc("OpenClipboard")
	pCloseClipboard                = user32.NewProc("CloseClipboard")
	pEmptyClipboard                = user32.NewProc("EmptyClipboard")
	pGetClipboardData              = user32.NewProc("GetClipboardData")
	pSetClipboardData              = user32.NewProc("SetClipboardData")
	pGetClipboardSequenceNumber    = user32.NewProc("GetClipboardSequenceNumber")
	pSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	pCreateCompatibleDC            = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection              = gdi32.NewProc("CreateDIBSection")
	pSelectObject                  = gdi32.NewProc("SelectObject")
	pBitBlt                        = gdi32.NewProc("BitBlt")
	pDeleteObject                  = gdi32.NewProc("DeleteObject")
	pDeleteDC                      = gdi32.NewProc("DeleteDC")
	pGlobalAlloc                   = kernel32.NewProc("GlobalAlloc")
	pGlobalLock                    = kernel32.NewProc("GlobalLock")
	pGlobalUnlock                  = kernel32.NewProc("GlobalUnlock")
	pSetThreadExecutionState       = kernel32.NewProc("SetThreadExecutionState")
	pDwmGetWindowAttribute         = dwmapi.NewProc("DwmGetWindowAttribute")
)

type winRect struct{ Left, Top, Right, Bottom int32 }

type winProvider struct {
	desktopMic
	inputMu                    sync.Mutex
	scrollCarryX, scrollCarryY float64

	clipMu    sync.Mutex
	ownSeq    uint32 // the clipboard sequence number after this host's own write
	awakeMu   sync.Mutex
	awakeStop chan struct{}

	pointer pointerCache
	wall    wallpaperStill
	block   inputBlock
	curtain winCurtain

	zoomedMu  sync.Mutex
	zoomedWas map[uint32]winPlacement
}

func NewProvider() (Provider, error) {
	// Physical pixels everywhere, so window rectangles, pictures and the cursor agree on a scaled
	// display. -4 is DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (Windows 10 1703+).
	if pSetProcessDpiAwarenessContext.Find() == nil {
		pSetProcessDpiAwarenessContext.Call(^uintptr(3))
	}
	undoLeftTurn()
	return &winProvider{}, nil
}

func (p *winProvider) Permissions() PermissionStatus {
	return PermissionStatus{HasGUI: true, ScreenRecording: true, Accessibility: true}
}

func (p *winProvider) RequestPermissions() {}

func (p *winProvider) LockStatus() ScreenLockStatus { return winLockStatus() }

type winGUIThreadInfo struct {
	cbSize        uint32
	flags         uint32
	hwndActive    uintptr
	hwndFocus     uintptr
	hwndCapture   uintptr
	hwndMenuOwner uintptr
	hwndMoveSize  uintptr
	hwndCaret     uintptr
	rcCaret       winRect
}

// TypingTarget inspects the focused Win32 control of windowID (or the foreground window for a
// whole-display stream): it flags password fields, recognizes native Edit/RichEdit/caret boxes, and
// returns TypingUnknown for Chromium/GPUI surfaces or background windows whose focus isn't visible
// to Win32 until focused.
func (p *winProvider) TypingTarget(windowID uint32) TypingTarget {
	if currentSession().attachment == winConsoleLogin {
		return TypingPassword
	}
	fg, _, _ := pGetForegroundWindow.Call()
	hwnd := uintptr(windowID)
	if protocol.IsDisplayStream(windowID) {
		hwnd = fg
	}
	if hwnd == 0 {
		return TypingUnknown
	}
	if r, _, _ := pIsWindow.Call(hwnd); r == 0 {
		return TypingUnknown
	}
	tid, _, _ := pGetWindowThreadProcessId.Call(hwnd, 0)
	if tid == 0 {
		return TypingUnknown
	}
	var gti winGUIThreadInfo
	gti.cbSize = uint32(unsafe.Sizeof(gti))
	if r, _, _ := pGetGUIThreadInfo.Call(tid, uintptr(unsafe.Pointer(&gti))); r == 0 {
		return TypingUnknown
	}
	if gti.hwndFocus == 0 {
		return TypingUnknown
	}
	var clsBuf [64]uint16
	n, _, _ := pGetClassNameW.Call(gti.hwndFocus, uintptr(unsafe.Pointer(&clsBuf[0])), uintptr(len(clsBuf)))
	cls := strings.ToLower(windows.UTF16ToString(clsBuf[:n]))
	const (
		gwlStyle      = ^uintptr(15) // -16
		esPassword    = 0x0020
		guiCaretBlink = 0x00000001
	)
	if cls == "edit" || strings.Contains(cls, "edit") {
		style, _, _ := pGetWindowLongW.Call(gti.hwndFocus, gwlStyle)
		if style&esPassword != 0 {
			return TypingPassword
		}
		return TypingTextBox
	}
	if strings.Contains(cls, "scintilla") || gti.hwndCaret != 0 || gti.flags&guiCaretBlink != 0 {
		return TypingTextBox
	}
	return TypingUnknown
}

var _ FocusInspector = (*winProvider)(nil)

// TextInputAt reports whether the click at (rx, ry) in windowID landed in an editable text box so
// mobile clients can automatically open or dismiss the on-screen keyboard.
// It combines Win32 focus/caret inspection (Edit, RichEdit, Scintilla, active caret) with the
// system cursor shape (IDC_IBEAM) so Chromium, Electron, WebView2, and UWP text fields work too.
func (p *winProvider) TextInputAt(windowID uint32, rx, ry float64) (editable, known bool) {
	if rx < 0 || ry < 0 {
		return false, false
	}
	switch p.TypingTarget(windowID) {
	case TypingTextBox, TypingPassword:
		return true, true
	}
	var ci winCursorInfo
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	if ok, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); ok != 0 && ci.Flags&1 != 0 && ci.HCursor != 0 {
		const idcIBeam = 32513
		ibeam, _, _ := pLoadCursorW.Call(0, idcIBeam)
		if ibeam != 0 && ci.HCursor == ibeam {
			return true, true
		}
		return false, true
	}
	return false, false
}

func (p *winProvider) UnlockScreen(password string, verifyOnly bool) (bool, error) {
	return false, errors.New("请在远程画面中的 Windows 登录界面解锁")
}

var systemAwake struct {
	mu   sync.Mutex
	stop chan struct{}
}

// KeepSystemAwake keeps the computer from sleeping on its own (保持唤醒); the display still sleeps.
func KeepSystemAwake(on bool) {
	systemAwake.mu.Lock()
	defer systemAwake.mu.Unlock()
	systemAwake.stop = holdExecutionState(systemAwake.stop, on, 0x1)
}

// holdExecutionState starts (on) or ends a locked thread holding SetThreadExecutionState(flags).
func holdExecutionState(stop chan struct{}, on bool, flags uintptr) chan struct{} {
	if !on {
		if stop != nil {
			close(stop)
		}
		return nil
	}
	if stop != nil {
		return stop
	}
	stop = make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		const esContinuous = 0x80000000
		pSetThreadExecutionState.Call(esContinuous | flags)
		<-stop
		pSetThreadExecutionState.Call(esContinuous)
	}()
	return stop
}

// SetPreventSleep keeps the computer and display awake: SetThreadExecutionState holds only while
// the thread that called it lives, so one locked thread holds it until asked to stop.
func (p *winProvider) SetPreventSleep(enable bool) error {
	p.awakeMu.Lock()
	defer p.awakeMu.Unlock()
	p.awakeStop = holdExecutionState(p.awakeStop, enable, 0x1|0x2) // system and display
	return nil
}

func (p *winProvider) Close() error {
	p.HidePrivacyCurtain()
	p.CloseMicrophone()
	p.restoreAllZoomed()
	winFit.settle()
	return p.SetPreventSleep(false)
}

// ---- windows ----

func windowRect(h windows.HWND) (x, y, w, hgt int, err error) {
	var r winRect
	if ok, _, e := pGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(&r))); ok == 0 {
		return 0, 0, 0, 0, fmt.Errorf("窗口 %d 不在了：%v", h, e)
	}
	return int(r.Left), int(r.Top), int(r.Right - r.Left), int(r.Bottom - r.Top), nil
}

func virtualScreen() (x, y, w, h int) {
	m := func(i uintptr) int { v, _, _ := pGetSystemMetrics.Call(i); return int(int32(v)) }
	return m(76), m(77), m(78), m(79) // SM_XVIRTUALSCREEN, SM_YVIRTUALSCREEN, SM_CXVIRTUALSCREEN, SM_CYVIRTUALSCREEN
}

// targetRect is a window's rectangle, or the chosen display's (or whole desktop's) for 0 or a display ID.
func targetRect(id uint32) (x, y, w, h int, err error) {
	if id == 0 || protocol.IsDisplayStream(id) {
		if v := fitShown.Load(); v != nil && monitorIndex(id, len(rawMonitors())) == v.monitor {
			return v.part.x, v.part.y, v.part.w, v.part.h, nil
		}
		if dx, dy, dw, dh, ok := displayRect(id); ok {
			return dx, dy, dw, dh, nil
		}
		x, y, w, h = virtualScreen()
		return x, y, w, h, nil
	}
	return windowRect(windows.HWND(uintptr(id)))
}

func windowText(h windows.HWND) string {
	n, _, _ := pGetWindowTextLengthW.Call(uintptr(h))
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	pGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), n+1)
	return windows.UTF16ToString(buf)
}

func processPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	return processImagePath(h)
}

func processImagePath(h windows.Handle) string {
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func appNameOf(path string) string {
	if path == "" {
		return ""
	}
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

func cloaked(h windows.HWND) bool {
	if pDwmGetWindowAttribute.Find() != nil {
		return false
	}
	var v uint32
	r, _, _ := pDwmGetWindowAttribute.Call(uintptr(h), 14 /* DWMWA_CLOAKED */, uintptr(unsafe.Pointer(&v)), 4)
	return r == 0 && v != 0
}

func (p *winProvider) ListWindows() ([]protocol.WindowInfo, error) {
	fg, _, _ := pGetForegroundWindow.Call()
	self := uint32(windows.GetCurrentProcessId())
	var out []protocol.WindowInfo
	for _, hwnd := range topWindows() {
		h := windows.HWND(hwnd)
		if v, _, _ := pIsWindowVisible.Call(hwnd); v == 0 || cloaked(h) {
			continue
		}
		const gwlExStyle = ^uintptr(19) // -20
		ex, _, _ := pGetWindowLongW.Call(hwnd, gwlExStyle)
		if ex&0x80 != 0 { // WS_EX_TOOLWINDOW: not on the taskbar
			continue
		}
		owner, _, _ := pGetWindow.Call(hwnd, 4) // GW_OWNER
		title := windowText(h)
		if title == "" && owner == 0 {
			continue
		}
		var pid uint32
		pGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == self {
			continue
		}
		x, y, w, hh, err := windowRect(h)
		if err != nil || w < 2 || hh < 2 {
			continue
		}
		path := processPath(pid)
		app := appNameOf(path)
		if path == "" {
			app = title
		}
		if app == "" {
			continue
		}
		frame := strings.EqualFold(app, "ApplicationFrameHost")
		store := storeAppID(hwnd, pid, frame)
		if frame {
			app, path = title, "" // the frame's own name and icon say nothing
			if store != "" {
				path = winAppsFolder + store
			}
		}
		minimized, _, _ := pIsIconic.Call(hwnd)
		scale := windowScale(hwnd)
		out = append(out, protocol.WindowInfo{
			WindowID:  uint32(hwnd),
			PID:       int(pid),
			AppName:   app,
			AppPath:   path,
			BundleID:  store,
			Title:     title,
			Bounds:    protocol.Rect{X: float64(x) / scale, Y: float64(y) / scale, Width: float64(w) / scale, Height: float64(hh) / scale},
			Minimized: minimized != 0,
			Focused:   hwnd == fg,
			IsPopup:   owner != 0,
		})
	}
	return out, nil
}

func (p *winProvider) ListDisplays() ([]protocol.DisplayInfo, error) {
	if s := currentSession(); s.attachment == winConsoleLogin {
		return []protocol.DisplayInfo{{DisplayID: winDisplayID, Name: "Windows 登录", Main: true,
			Bounds: protocol.Rect{Width: float64(s.login.w), Height: float64(s.login.h)}}}, nil
	}
	return enumWinDisplays(), nil
}

func validWindow(id uint32) (windows.HWND, error) {
	h := windows.HWND(uintptr(id))
	if v, _, _ := pIsWindow.Call(uintptr(h)); v == 0 {
		return 0, fmt.Errorf("窗口 %d 不在了", id)
	}
	return h, nil
}

// WindowGone: see WindowChecker. A window closed to the tray is still there, but hidden.
func (p *winProvider) WindowGone(windowID uint32) bool {
	h, err := validWindow(windowID)
	if err != nil {
		return true
	}
	v, _, _ := pIsWindowVisible.Call(uintptr(h))
	return v == 0
}

// FocusWindow restores a minimized window and brings it to the front.
func (p *winProvider) FocusWindow(windowID uint32) error {
	h, err := validWindow(windowID)
	if err != nil {
		return err
	}
	if !bringToFront(uintptr(h)) {
		return errors.New("Windows 没让这个窗口到前台")
	}
	return nil
}

// CloseWindow: see WindowCloser. Posted, not sent: an app that asks about unsaved work answers late.
func (p *winProvider) CloseWindow(windowID uint32) error {
	h, err := validWindow(windowID)
	if err != nil {
		return err
	}
	const wmClose = 0x0010
	if ok, _, _ := pPostMessage.Call(uintptr(h), wmClose, 0, 0); ok == 0 {
		return errors.New("Windows 没让关掉这个窗口")
	}
	return nil
}

// windowScale is how many pixels a point is for a window: 1.5 on a screen at 150 %. Devices go by
// points, as a Mac gives them, and ask for a window so many points wide.
func windowScale(h uintptr) float64 {
	if pGetDpiForWindow.Find() != nil {
		return 1
	}
	if dpi, _, _ := pGetDpiForWindow.Call(h); dpi >= 96 {
		return float64(dpi) / 96
	}
	return 1
}

func (p *winProvider) ResizeWindow(windowID uint32, width, height float64) error {
	h, err := validWindow(windowID)
	if err != nil {
		return err
	}
	if width < 1 || height < 1 {
		return errors.New("窗口大小不对")
	}
	hwnd := uintptr(h)
	scale := windowScale(hwnd)
	targetW := int(math.Round(width * scale))
	targetH := int(math.Round(height * scale))

	// Record the original Win32 placement (position, size, and normal/maximized state) before
	// any resize or work-area clamping so RestoreWindow puts normal and maximized windows alike
	// back exactly where they were.
	wp := winPlacement{Length: uint32(unsafe.Sizeof(winPlacement{}))}
	hasWP := false
	if ok, _, _ := pGetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&wp))); ok != 0 {
		hasWP = true
		p.zoomedMu.Lock()
		if p.zoomedWas == nil {
			p.zoomedWas = map[uint32]winPlacement{}
		}
		if _, exists := p.zoomedWas[windowID]; !exists {
			p.zoomedWas[windowID] = wp
		}
		p.zoomedMu.Unlock()
	}

	// Maximized or minimized Win32 windows ignore SetWindowPos sizing unless restored to normal state
	// first. Clamp the restored position inside the monitor's work area so GPU DXGI capture stays active.
	zoomed, _, _ := pIsZoomed.Call(hwnd)
	iconic, _, _ := pIsIconic.Call(hwnd)
	if (zoomed != 0 || iconic != 0) && hasWP {
		win, seen, hasFrame := frameOf(h)
		padW, padH := 0, 0
		if hasFrame && win.w >= seen.w && win.h >= seen.h {
			padW, padH = win.w-seen.w, win.h-seen.h
		}
		x, y := int(wp.Normal.Left), int(wp.Normal.Top)
		for _, m := range rawMonitors() {
			area, work := toFit(m.rect), toFit(m.work)
			if !hasFrame || seen.overlap(area).w*2 >= seen.w {
				x = max(work.x, min(x, work.x+max(0, work.w-(targetW+padW))))
				y = max(work.y, min(y, work.y+max(0, work.h-(targetH+padH))))
				break
			}
		}
		next := wp
		next.ShowCmd = 1 // SW_SHOWNORMAL
		next.Normal = winRect{
			Left:   int32(x),
			Top:    int32(y),
			Right:  int32(x + targetW + padW),
			Bottom: int32(y + targetH + padH),
		}
		_ = setPlacement(hwnd, &next)
	}

	// Account for Win10/11 invisible DWM resize borders so the visible frame matches the requested points,
	// and nudge off-screen (-8, -8) origins back into the monitor so DXGI Desktop Duplication can capture it.
	win, seen, hasFrame := frameOf(h)
	padW, padH := 0, 0
	if hasFrame && win.w >= seen.w && win.h >= seen.h {
		padW, padH = win.w-seen.w, win.h-seen.h
	}
	const swpNoMove, swpNoZOrder, swpNoActivate = 0x2, 0x4, 0x10
	flags := uintptr(swpNoMove | swpNoZOrder | swpNoActivate)
	moveX, moveY := 0, 0
	if hasFrame {
		for _, m := range rawMonitors() {
			area, work := toFit(m.rect), toFit(m.work)
			if seen.overlap(area).w*2 >= seen.w {
				if seen.x < area.x || seen.y < area.y {
					nx := max(work.x, seen.x) - (seen.x - win.x)
					ny := max(work.y, seen.y) - (seen.y - win.y)
					moveX, moveY = nx, ny
					flags = swpNoZOrder | swpNoActivate
				}
				break
			}
		}
	}
	if !placeWindow(hwnd, moveX, moveY, targetW+padW, targetH+padH, flags) {
		return errors.New("改不了窗口大小")
	}
	return nil
}

func (p *winProvider) RestoreWindow(windowID uint32) bool {
	p.zoomedMu.Lock()
	wp, ok := p.zoomedWas[windowID]
	if ok {
		delete(p.zoomedWas, windowID)
	}
	p.zoomedMu.Unlock()
	if !ok {
		return false
	}
	h, err := validWindow(windowID)
	if err != nil {
		return false
	}
	const async, noActivate = 4, 4
	wp.Flags |= async
	if wp.ShowCmd == 1 {
		wp.ShowCmd = noActivate
	}
	return setPlacement(uintptr(h), &wp)
}

func (p *winProvider) restoreAllZoomed() {
	p.zoomedMu.Lock()
	all := p.zoomedWas
	p.zoomedWas = nil
	p.zoomedMu.Unlock()
	for id, wp := range all {
		if h, err := validWindow(id); err == nil {
			wp.Flags |= 4
			_ = setPlacement(uintptr(h), &wp)
		}
	}
}

// ---- pictures ----

// grab is a w×h picture (BGRX, w*4 bytes a row) of a window (PrintWindow, which draws it even when
// covered) or of the desktop from (x, y), optionally compositing the live cursor onto displays.
func grab(id uint32, x, y, w, h int, showCursor bool) ([]byte, error) {
	if w <= 0 || h <= 0 {
		return nil, errors.New("窗口没有大小")
	}
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("拿不到屏幕")
	}
	defer pReleaseDC.Call(0, screen)
	mem, _, _ := pCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil, errors.New("CreateCompatibleDC 失败")
	}
	defer pDeleteDC.Call(mem)
	type bitmapInfoHeader struct {
		Size                         uint32
		Width, Height                int32
		Planes, BitCount             uint16
		Compression, SizeImage       uint32
		XPels, YPels, ClrUsed, ClrIm uint32
	}
	bi := bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	bmp, _, _ := pCreateDIBSection.Call(mem, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return nil, errors.New("CreateDIBSection 失败")
	}
	defer pDeleteObject.Call(bmp)
	old, _, _ := pSelectObject.Call(mem, bmp)
	defer pSelectObject.Call(mem, old)
	ok := uintptr(0)
	isDisplay := id == 0 || protocol.IsDisplayStream(id)
	if !isDisplay {
		ok, _, _ = pPrintWindow.Call(uintptr(id), mem, 2) // PW_RENDERFULLCONTENT
	}
	if ok == 0 {
		const srcCopy, captureBlt = 0x00CC0020, 0x40000000
		ok, _, _ = pBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screen, uintptr(x), uintptr(y), srcCopy|captureBlt)
	}
	if ok == 0 {
		return nil, errors.New("截图失败")
	}
	if showCursor && isDisplay {
		drawWinCursor(mem, x, y)
	}
	pix := make([]byte, w*h*4)
	copy(pix, unsafe.Slice((*byte)(bits), len(pix)))
	return pix, nil
}

var winLayout = pixelLayout{2, 1, 0}

// shownRect is targetRect, or while the secure desktop shows in its place the display that has it: a
// prompt is then answered from a window's picture too, and isn't cut to a phone's part.
func shownRect(id uint32, secure bool) (x, y, w, h int, err error) {
	if secure {
		if id != 0 && !protocol.IsDisplayStream(id) {
			id = 0
		}
		if x, y, w, h, ok := displayRect(id); ok {
			return x, y, w, h, nil
		}
	}
	return targetRect(id)
}

func shot(id uint32, showCursor, secure bool) (pix []byte, w, h int, sum uint64, err error) {
	x, y, w, h, err := shownRect(id, secure)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	if secure {
		pix, err = adminPicture.grabSecure(x, y, w, h, showCursor)
	} else {
		pix, err = grab(id, x, y, w, h, showCursor)
	}
	if err != nil {
		return nil, 0, 0, 0, err
	}
	return pix, w, h, maphash.Bytes(pictureSeed, pix), nil
}

func jpegOf(pix []byte, w, h, maxW, quality int) ([]byte, int, int, error) {
	dw, dh := fitWidth(w, h, maxW)
	img := scaleToRGBA(pix, w, h, w*4, winLayout, dw, dh)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: min(100, max(1, quality))}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), dw, dh, nil
}

var pictureSeed = maphash.MakeSeed()

func (p *winProvider) WindowThumbnail(windowID uint32, maxWidth int) ([]byte, int, int, error) {
	if maxWidth <= 0 {
		maxWidth = 480
	}
	if windowID == protocol.WallpaperStillID {
		return p.wallpaper(maxWidth)
	}
	if a := currentSession().attachment; a == winDisconnected || a == winConsoleLogin {
		return nil, 0, 0, errSessionDisconnected
	}
	pix, w, h, _, err := shot(windowID, false, false)
	if err != nil {
		return nil, 0, 0, err
	}
	return jpegOf(pix, w, h, maxWidth, 70)
}

type winStreamCtrl struct {
	done    chan struct{}
	mu      sync.Mutex
	opts    StreamOptions
	wantKey atomic.Bool
}

func (c *winStreamCtrl) CaptureDone() <-chan struct{} { return c.done }

// RequestKeyframe has the next picture decodable on its own.
func (c *winStreamCtrl) RequestKeyframe() { c.wantKey.Store(true) }

// SetDisplayFit changes the shape the display is shown in: the device turned.
func (c *winStreamCtrl) SetDisplayFit(width, height int, exact bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opts.FitWidth, c.opts.FitHeight, c.opts.FitExact = width, height, exact
}

func (c *winStreamCtrl) Update(opts StreamOptions) {
	c.mu.Lock()
	defer c.mu.Unlock()
	opts.WindowID, opts.Codec = c.opts.WindowID, c.opts.Codec
	opts.FitWidth, opts.FitHeight, opts.FitExact = c.opts.FitWidth, c.opts.FitHeight, c.opts.FitExact
	c.opts = normalizeStream(opts)
}

func (c *winStreamCtrl) get() StreamOptions {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.opts
}

func normalizeStream(o StreamOptions) StreamOptions {
	if o.MaxFPS <= 0 {
		o.MaxFPS = 30
	}
	o.MaxFPS = min(o.MaxFPS, MaxStreamFPS)
	if o.MaxWidth <= 0 {
		o.MaxWidth = 1920
	}
	if o.Quality <= 0 {
		o.Quality = 75
	}
	o.Quality = min(o.Quality, 100)
	return o
}

// winSettle is how many more times a picture that no longer changes is encoded: video is coarse
// while things move, and gets sharp in these.
const winSettle = 12

// StartWindowStream sends a window or the desktop as H.264 when asked for video, else as JPEG
// pictures: as fast as MaxFPS allows, only when they change (at least every 2 s).
func (p *winProvider) StartWindowStream(ctx context.Context, opts StreamOptions, onFrame func(CapturedFrame)) (StreamController, error) {
	if _, _, _, _, err := targetRect(opts.WindowID); err != nil {
		return nil, err
	}
	ctrl := &winStreamCtrl{opts: normalizeStream(opts), done: make(chan struct{})}
	display := protocol.IsDisplayStream(opts.WindowID)
	if !display {
		if a := currentSession().attachment; a != winDisconnected && a != winConsoleLogin {
			// Unminimize and bring the target window forward so GPU DXGI Desktop Duplication can capture it
			// directly at full frame rate instead of falling back to CPU PrintWindow behind covering windows.
			_ = bringToFront(uintptr(opts.WindowID))
		}
	}
	mfThread(func() {
		defer close(ctrl.done)
		var seq uint64
		s := winStream{ctrl: ctrl, send: func(cf CapturedFrame) {
			seq++
			cf.Seq, cf.WindowID = seq, opts.WindowID
			onFrame(cf)
		}}
		defer s.close()
		if display {
			defer func() { winFit.end(ctrl, context.Cause(ctx) == ErrViewerStopped) }()
		}
		session := currentSession()
		s.reset()
		var lastErr string
		due := time.Now()
		for ctx.Err() == nil {
			now := currentSession()
			if now != session {
				session = now
				s.reset()
				due = time.Now()
			}
			if session.attachment == winDisconnected {
				// Don't resize displays or grab stale pixels while Windows has
				// no active desktop. Keep the stream alive for reconnection.
				select {
				case <-ctx.Done():
					return
				case <-time.After(sessionPoll):
					continue
				}
			}
			o := ctrl.get()
			o.MaxFPS = s.pace(o)
			if session.attachment == winConsoleLogin {
				o.MaxFPS = min(o.MaxFPS, 10)
			} else if display {
				s.fitDisplay(o)
			}
			sent, err := s.next(ctx, o, session.login)
			switch {
			case err != nil:
				if msg := err.Error(); msg != lastErr {
					log.Printf("Windows 图形: 窗口 %d 截图失败：%v", opts.WindowID, err)
					lastErr = msg
				}
			case sent:
				lastErr = ""
			}
			// By the clock, not from now: a wait that takes a little longer doesn't add up.
			due = due.Add(time.Second / time.Duration(o.MaxFPS))
			wait := time.Until(due)
			if wait < 0 {
				due = time.Now()
			}
			if err != nil {
				wait = 500 * time.Millisecond
			}
			if wait <= 0 {
				continue
			}
			select {
			case <-ctx.Done():
			case <-time.After(wait):
			}
		}
	})
	return ctrl, nil
}

// winStream takes a stream's pictures, all on one thread. A videoLine encodes them on another, so
// that the next one is taken meanwhile.
type winStream struct {
	ctrl     *winStreamCtrl
	send     func(CapturedFrame)
	video    bool
	applied  *displayFit
	view     screenView // the picture from the graphics card, when it has it
	line     *videoLine // from the first video picture on
	lastSum  uint64
	lastSent time.Time
	still    int // times the same picture was handed on

	hz   int // how often the display refreshes, asked at hzAt
	hzAt time.Time
}

type displayFit struct {
	width, height int
	exact         bool
}

// Apply the latest requested shape once per change and again when Windows
// attaches a new display. No display changes while the session is disconnected.
func (s *winStream) fitDisplay(o StreamOptions) {
	next := displayFit{o.FitWidth, o.FitHeight, o.FitExact}
	if s.applied == nil || *s.applied != next {
		if next.width > 0 && next.height > 0 {
			winFit.begin(s.ctrl, o.WindowID, next.width, next.height, next.exact)
		} else {
			winFit.asIs()
		}
		s.applied = &next
	} else if next.width > 0 && next.height > 0 {
		winFit.tick(s.ctrl)
	}
}

func (s *winStream) close() {
	s.view.close()
	if s.line != nil {
		close(s.line.jobs)
		<-s.line.done
		s.line = nil
	}
}

// reset discards the old desktop, including DXGI's cached frame and retry
// delay. Wait for the old encoder to finish before reusing the send callback
// (and its sequence counter) or asking for the next keyframe.
func (s *winStream) reset() {
	if t := s.view.tap; t != nil {
		t.mu.Lock()
		t.dead = true // other streams must also reopen this shared duplication
		t.mu.Unlock()
	}
	s.close()
	o := s.ctrl.get()
	*s = winStream{ctrl: s.ctrl, send: s.send, video: protocol.IsVideo(o.Codec) || o.Codec == protocol.CodecHEVC444}
	s.ctrl.RequestKeyframe()
}

// pace is how many pictures a second to make. More than 60 only while the graphics card does all of
// the work, and never more than the display shows: the rest would be the same pictures again.
func (s *winStream) pace(o StreamOptions) int {
	if o.MaxFPS <= 60 {
		return o.MaxFPS
	}
	if s.line == nil || !s.line.onCard.Load() {
		return 60
	}
	if time.Since(s.hzAt) > 2*time.Second {
		s.hz, s.hzAt = refreshRate(o.WindowID), time.Now()
	}
	return max(60, min(o.MaxFPS, s.hz))
}

// next sends the picture there is now, if it is new.
func (s *winStream) next(ctx context.Context, o StreamOptions, login loginDisplay) (sent bool, err error) {
	failed := s.video && s.line != nil && s.line.failed.Load()
	if failed {
		s.video = false
		s.close()
	}
	secure := login.valid() || secureShown()
	limits := winVideoLimits{maxWidth: o.MaxWidth, limitHeight: s.line != nil && s.line.limitHeight.Load()}
	var pic nv12Picture
	var sum uint64
	if s.video && !secure {
		wait := time.Duration(0)
		if s.still >= winSettle && !s.ctrl.wantKey.Load() {
			wait = time.Second / time.Duration(o.MaxFPS) // nothing to do but to wait for a change
		}
		var nv []byte
		var ok bool
		if nv, pic.w, pic.h, sum, ok = s.view.nv12(o.WindowID, limits, o.ShowCursor, wait); ok {
			pic.fill = func(dst []byte) { copy(dst, nv) }
		}
	}
	fromCard := pic.fill != nil
	began := time.Now()
	var pix []byte
	var w, h int
	if !fromCard {
		if login.valid() {
			w, h = login.w, login.h
			pix, err = loginPicture.grabSecure(login.x, login.y, w, h, o.ShowCursor)
			if err == nil {
				sum = maphash.Bytes(pictureSeed, pix)
			}
		} else {
			pix, w, h, sum, err = shot(o.WindowID, o.ShowCursor, secure)
		}
		if err != nil {
			return false, err
		}
		pic.w, pic.h = limits.size(w, h)
		pic.fill = func(dst []byte) {
			px, stride, lay := scaledPixels(pix, w, h, winLayout, pic.w, pic.h)
			toNV12(dst, pic.w, px, stride, pic.w, pic.h, lay)
		}
	}
	changed := sum != s.lastSum
	due := failed || changed || time.Since(s.lastSent) >= 2*time.Second
	at := uint64(began.UnixMicro())
	if s.video {
		if changed {
			s.still = 0
		}
		if !due && s.still >= winSettle && !s.ctrl.wantKey.Load() {
			return false, nil
		}
		if s.line == nil {
			s.line = newVideoLine(s.ctrl, s.send)
		}
		select {
		case <-ctx.Done():
			return false, nil
		case s.line.jobs <- videoJob{o: o, pic: pic, fromCard: fromCard, at: at}:
		}
		if fromCard {
			s.view.maker.lent = true
		}
		s.still++
		s.lastSum, s.lastSent = sum, time.Now()
		return true, nil
	}
	if !due {
		return false, nil
	}
	data, dw, dh, err := jpegOf(pix, w, h, o.MaxWidth, o.Quality)
	if err != nil {
		return false, err
	}
	s.lastSum, s.lastSent = sum, time.Now()
	s.send(CapturedFrame{TimestampUs: at, Width: uint32(dw), Height: uint32(dh), Codec: protocol.CodecJPEG, Data: data})
	return true, nil
}

// nv12Picture is a picture for the encoder: its size, and what writes it.
type nv12Picture struct {
	w, h int
	fill func(dst []byte)
}

type videoJob struct {
	o        StreamOptions
	pic      nv12Picture
	fromCard bool
	at       uint64
}

// videoLine encodes a stream's pictures and sends them, on a thread of its own. It takes the next one
// only when done with the last, so what the last was read from is free again by then. Close jobs to
// end it.
type videoLine struct {
	ctrl        *winStreamCtrl
	jobs        chan videoJob
	done        chan struct{}
	onCard      atomic.Bool // the graphics card did all of the last picture
	failed      atomic.Bool // no video here: nothing more comes out
	limitHeight atomic.Bool // retry at the old height before giving up on H.264

	enc    *mfEncoder
	noCard bool // the graphics card's encoder failed this stream
}

func newVideoLine(ctrl *winStreamCtrl, send func(CapturedFrame)) *videoLine {
	l := &videoLine{ctrl: ctrl, jobs: make(chan videoJob), done: make(chan struct{})}
	mfThread(func() {
		defer close(l.done)
		defer l.dropEncoder()
		for j := range l.jobs {
			if l.failed.Load() {
				continue // the taker hasn't noticed yet
			}
			if j.pic.h > encShortSide && l.limitHeight.Load() {
				continue // captured while the previous frame was still being encoded
			}
			data, key, err := l.encode(j.o, j.pic)
			if err != nil {
				l.dropEncoder()
				if j.pic.h > encShortSide {
					log.Printf("Windows 图形: 编不了 %d×%d，改用最高 %d 像素重试：%v", j.pic.w, j.pic.h, encShortSide, err)
					l.onCard.Store(false)
					l.limitHeight.Store(true)
					l.ctrl.RequestKeyframe()
					continue
				}
				log.Printf("Windows 图形: 编不了视频，改发图片：%v", err)
				l.failed.Store(true)
				continue
			}
			l.onCard.Store(j.fromCard && l.enc.onCard())
			if len(data) > 0 {
				made := PictureMaker{Capture: captureName(j.fromCard), Encoder: "Microsoft", OnCard: l.enc.onCard()}
				if made.OnCard {
					made.Encoder = l.enc.name
				}
				send(CapturedFrame{Made: made, TimestampUs: j.at, Width: uint32(j.pic.w), Height: uint32(j.pic.h), Codec: protocol.CodecH264, Keyframe: key, Data: data})
			}
		}
	})
	return l
}

func (l *videoLine) dropEncoder() {
	if l.enc != nil {
		l.enc.close()
		l.enc = nil
	}
}

func (l *videoLine) encode(o StreamOptions, pic nv12Picture) (data []byte, key bool, err error) {
	rate := videoBitrate(pic.w, pic.h, o.Quality, o.MaxFPS, o.Boost)
	forceKey := l.ctrl.wantKey.Swap(false)
	for {
		// An encoder told of 60 pictures a second would spend twice its bits on 120.
		if l.enc == nil || l.enc.w != pic.w || l.enc.h != pic.h || max(60, l.enc.fps) != max(60, o.MaxFPS) {
			l.dropEncoder()
			if l.enc, err = newWinEncoder(pic.w, pic.h, rate, o.MaxFPS, !l.noCard); err != nil {
				return nil, false, err
			}
		}
		l.enc.setBitrate(rate)
		data, key, err = l.enc.encodeNV12(pic.fill, forceKey)
		// A card that rejects a tall picture may still work at the old height.
		// Retry there without disabling it for other streams.
		if err == nil || !l.enc.onCard() || pic.h > encShortSide {
			return data, key, err
		}
		log.Printf("Windows 图形: 显卡编不了视频，改用处理器：%v", err)
		if l.enc.outs == 0 && pic.w*pic.h >= 640*360 { // some take no small ones
			cardCantEncode.Store(true)
		}
		l.noCard = true
		l.dropEncoder()
	}
}

// ---- input ----

// mouseInput and keybdInput are INPUT's union members, laid out as in C on 32- and 64-bit Windows.
type mouseInput struct {
	Dx, Dy                 int32
	MouseData, Flags, Time uint32
	Extra                  uintptr
}

type keybdInput struct {
	Vk, Scan    uint16
	Flags, Time uint32
	Extra       uintptr
	_           [8]byte // the union is as large as MOUSEINPUT
}

type mouseINPUT struct {
	Type uint32
	Mi   mouseInput
}

type keybdINPUT struct {
	Type uint32
	Ki   keybdInput
}

func (input *adminLink) sendKeys(keys []winKey) bool {
	if len(keys) == 0 {
		return true
	}
	in := make([]keybdINPUT, len(keys))
	for i, k := range keys {
		in[i].Type = 1 // INPUT_KEYBOARD
		in[i].Ki.Vk = k.vk
		if k.unicode != 0 {
			in[i].Ki.Scan = k.unicode
			in[i].Ki.Flags |= 0x4 // KEYEVENTF_UNICODE
		}
		if k.up {
			in[i].Ki.Flags |= 0x2 // KEYEVENTF_KEYUP
		}
		if isExtendedVK(k.vk) {
			in[i].Ki.Flags |= 0x1
		}
	}
	return input.playInput(unsafe.Pointer(&in[0]), len(in), unsafe.Sizeof(in[0]))
}

func isExtendedVK(vk uint16) bool {
	switch vk {
	case vkPrior, vkNext, vkEnd, vkHome, vkLeft, vkUp, vkRight, vkDown, vkDelete, vkLWin:
		return true
	}
	return false
}

// Keep the outcome local to this event. Always finish key/button releases, even
// when an earlier part failed, and never retry a partially delivered sequence.
type inputAttempt struct {
	*adminLink
	failed bool
}

func (input *inputAttempt) sendKeys(keys []winKey) {
	if !input.adminLink.sendKeys(keys) {
		input.failed = true
	}
}

func (input *inputAttempt) sendMouse(flags, data uint32) {
	in := mouseINPUT{Type: 0, Mi: mouseInput{Flags: flags, MouseData: data}}
	if !input.playInput(unsafe.Pointer(&in), 1, unsafe.Sizeof(in)) {
		input.failed = true
	}
}

func mouseButtonFlags(b int, down bool) uint32 {
	switch b {
	case 1:
		if down {
			return 0x8 // RIGHTDOWN
		}
		return 0x10
	case 2:
		if down {
			return 0x20 // MIDDLEDOWN
		}
		return 0x40
	}
	if down {
		return 0x2 // LEFTDOWN
	}
	return 0x4
}

func (input *inputAttempt) withMods(mods []uint16, f func()) {
	var down, up []winKey
	for _, m := range mods {
		down = append(down, winKey{vk: m})
		up = append([]winKey{{vk: m, up: true}}, up...)
	}
	input.sendKeys(down)
	f()
	input.sendKeys(up)
}

// InjectInput plays the clients' mouse and keys through SendInput. RX, RY (0–1) are of the window's
// rectangle, or of the whole desktop for a display ID.
func (p *winProvider) InjectInput(ev protocol.InputEvent) error {
	p.inputMu.Lock()
	defer p.inputMu.Unlock()
	// Bind the entire event to one pipe. If sign-in finishes halfway
	// through a key sequence, its tail cannot land on the user's desktop.
	session := currentSession()
	if session.attachment == winDisconnected {
		return errSessionDisconnected
	}
	input := inputAttempt{adminLink: &adminInput}
	secure := session.attachment == winConsoleLogin || secureShown()
	var wx, wy, ww, wh int
	if session.attachment == winConsoleLogin {
		input.adminLink = &loginInput
		d := session.login
		wx, wy, ww, wh = d.x, d.y, d.w, d.h
	} else {
		var err error
		wx, wy, ww, wh, err = shownRect(ev.WindowID, secure)
		if err != nil {
			return err
		}
	}
	rx, ry := math.Min(1, math.Max(0, ev.RX)), math.Min(1, math.Max(0, ev.RY))
	px := wx + min(ww-1, int(rx*float64(ww)))
	py := wy + min(wh-1, int(ry*float64(wh)))
	isWindow := ev.WindowID != 0 && !protocol.IsDisplayStream(ev.WindowID)
	focus := func() {
		if isWindow && !secure {
			_ = p.FocusWindow(ev.WindowID)
		}
	}
	move := func() {
		if !input.loginOnly {
			wakePointer()
		}
		if !input.setCursor(px, py) {
			input.failed = true
		}
	}
	mods := winModifierVKs(ev.Modifiers)
	var blocked string
	if !secure && checksInputTarget(ev.Kind) && !input.up() {
		blocked = blockedTarget(ev, px, py)
	}

	switch ev.Kind {
	case protocol.InputMouseMove, protocol.InputMouseDrag:
		if ev.Game {
			delta := func(v float64) int32 { return int32(math.Round(max(-32767, min(32767, v)))) }
			in := mouseINPUT{Mi: mouseInput{Flags: 1, Dx: delta(ev.DeltaX), Dy: delta(ev.DeltaY)}}
			if !input.playInput(unsafe.Pointer(&in), 1, unsafe.Sizeof(in)) {
				input.failed = true
			}
			break
		}
		move()
		input.sendMouse(0x1, 0) // MOVE (0, 0): lets apps see the move
	case protocol.InputMouseDown:
		focus()
		if !ev.Game {
			move()
		}
		input.withMods(mods, func() { input.sendMouse(mouseButtonFlags(ev.Button, true), 0) })
	case protocol.InputMouseUp:
		if !ev.Game {
			move()
		}
		input.withMods(mods, func() { input.sendMouse(mouseButtonFlags(ev.Button, false), 0) })
	case protocol.InputMouseScroll:
		move()
		// The clients send pixels; Windows takes WHEEL_DELTA (120) a notch.
		var ny, nx int
		ny, p.scrollCarryY = x11WheelClicks(ev.DeltaY, p.scrollCarryY)
		nx, p.scrollCarryX = x11WheelClicks(ev.DeltaX, p.scrollCarryX)
		input.withMods(mods, func() {
			if ny != 0 {
				input.sendMouse(0x800, uint32(int32(ny*120))) // WHEEL, positive: up
			}
			if nx != 0 {
				input.sendMouse(0x1000, uint32(int32(-nx*120))) // HWHEEL, positive: right
			}
		})
	case protocol.InputKeyDown, protocol.InputKeyUp, protocol.InputKeyShortcut:
		focus()
		name := ev.Key
		if name == "" {
			n, ok := macKeyNames[ev.KeyCode]
			if !ok {
				return fmt.Errorf("不认识的按键代码 %d", ev.KeyCode)
			}
			name = n
		}
		vk, ok := winVKForName(name)
		if !ok {
			if rs := []rune(name); len(rs) == 1 && len(mods) == 0 {
				input.typeText(name)
				return p.inputResult(ev.Kind, &input, blocked)
			}
			return fmt.Errorf("不认识的按键 %q", name)
		}
		switch ev.Kind {
		case protocol.InputKeyDown:
			for _, m := range mods {
				input.sendKeys([]winKey{{vk: m}})
			}
			input.sendKeys([]winKey{{vk: vk}})
		case protocol.InputKeyUp:
			input.sendKeys([]winKey{{vk: vk, up: true}})
			for i := len(mods) - 1; i >= 0; i-- {
				input.sendKeys([]winKey{{vk: mods[i], up: true}})
			}
		default:
			input.withMods(mods, func() { input.sendKeys([]winKey{{vk: vk}, {vk: vk, up: true}}) })
		}
	case protocol.InputIMEText:
		focus()
		if ev.Text != "" {
			input.typeText(ev.Text)
		}
		switch ev.Submit {
		case protocol.SubmitEnter:
			time.Sleep(15 * time.Millisecond)
			input.sendKeys([]winKey{{vk: vkReturn}, {vk: vkReturn, up: true}})
		case protocol.SubmitCmdEnter:
			time.Sleep(15 * time.Millisecond)
			input.withMods([]uint16{vkControl}, func() { input.sendKeys([]winKey{{vk: vkReturn}, {vk: vkReturn, up: true}}) })
		}
	default:
		return fmt.Errorf("不支持的输入类型 %q", ev.Kind)
	}
	return p.inputResult(ev.Kind, &input, blocked)
}

// typeText types any text as Unicode key events, whatever the keyboard layout; new lines are Enter.
func (input *inputAttempt) typeText(text string) {
	var keys []winKey
	for _, r := range strings.ReplaceAll(text, "\r\n", "\n") {
		switch r {
		case '\n', '\r':
			keys = append(keys, winKey{vk: vkReturn}, winKey{vk: vkReturn, up: true})
			continue
		case '\t':
			keys = append(keys, winKey{vk: vkTab}, winKey{vk: vkTab, up: true})
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			keys = append(keys, winKey{unicode: u}, winKey{unicode: u, up: true})
		}
	}
	for len(keys) > 0 { // in pieces, so a long text doesn't overrun the input queue
		n := min(len(keys), 64)
		input.sendKeys(keys[:n])
		keys = keys[n:]
		if len(keys) > 0 {
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// ---- clipboard ----

const cfUnicodeText = 13

func openClipboard() bool {
	for i := 0; i < 10; i++ { // another app may hold it for a moment
		if ok, _, _ := pOpenClipboard.Call(0); ok != 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// ReadClipboard reports the clipboard's text when it changed since lastChange (its sequence number),
// not when the change was this host's own.
func (p *winProvider) ReadClipboard(lastChange int64) (string, int64, bool) {
	s, _, _ := pGetClipboardSequenceNumber.Call()
	cur := int64(uint32(s))
	if cur == lastChange {
		return "", cur, false
	}
	p.clipMu.Lock()
	own := uint32(s) == p.ownSeq
	p.clipMu.Unlock()
	if own || !openClipboard() {
		return "", cur, false
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", cur, false
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		return "", cur, false
	}
	defer pGlobalUnlock.Call(h)
	text := windows.UTF16PtrToString((*uint16)(ptrOf(ptr)))
	return strings.ReplaceAll(text, "\r\n", "\n"), cur, true
}

func (p *winProvider) WriteClipboard(text string) error {
	u := utf16.Encode([]rune(strings.ReplaceAll(text, "\n", "\r\n")))
	u = append(u, 0)
	if !openClipboard() {
		return errors.New("剪贴板被别的程序占着")
	}
	if err := setClipboardText(u); err != nil {
		pCloseClipboard.Call()
		return err
	}
	pCloseClipboard.Call()
	s, _, _ := pGetClipboardSequenceNumber.Call()
	p.clipMu.Lock()
	p.ownSeq = uint32(s)
	p.clipMu.Unlock()
	return nil
}

func setClipboardText(u []uint16) error {
	pEmptyClipboard.Call()
	const gmemMoveable = 0x2
	h, _, _ := pGlobalAlloc.Call(gmemMoveable, uintptr(len(u)*2))
	if h == 0 {
		return errors.New("GlobalAlloc 失败")
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		return errors.New("GlobalLock 失败")
	}
	copy(unsafe.Slice((*uint16)(ptrOf(ptr)), len(u)), u)
	pGlobalUnlock.Call(h)
	if r, _, e := pSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		return fmt.Errorf("写不进剪贴板：%v", e)
	}
	return nil
}

// ptrOf is memory a Windows call returned as a number (GlobalLock), as a pointer.
func ptrOf(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func (p *winProvider) PowerActions() []string {
	return []string{protocol.PowerLock, protocol.PowerSleep, protocol.PowerRestart, protocol.PowerShutdown, protocol.PowerLogout}
}

func (p *winProvider) Power(action string) error {
	switch action {
	case protocol.PowerLock:
		return runPower("rundll32.exe", "user32.dll,LockWorkStation")
	case protocol.PowerSleep:
		return runPower("rundll32.exe", "powrprof.dll,SetSuspendState", "0,1,0")
	case protocol.PowerRestart:
		return runPower("shutdown.exe", "/r", "/t", "0")
	case protocol.PowerShutdown:
		return runPower("shutdown.exe", "/s", "/t", "0")
	case protocol.PowerLogout:
		return runPower("shutdown.exe", "/l")
	}
	return errors.New("unknown power action " + action)
}

// CaptureName is the way that always works; each picture tells its own.
func (p *winProvider) CaptureName() string { return captureName(false) }

// captureName: the graphics card's pictures come from DXGI; PrintWindow and BitBlt are both GDI.
func captureName(fromCard bool) string {
	if fromCard {
		return "DXGI"
	}
	return "GDI"
}
