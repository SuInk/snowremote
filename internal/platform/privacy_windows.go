package platform

import (
	"errors"
	"runtime"
	"slices"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var _ InteractiveCurtain = (*winProvider)(nil)

// A curtain never takes focus or blocks input. Its owner thread keeps the local
// exit shortcut live even when the remote connection stalls.
type winCurtain struct {
	mu         sync.Mutex
	stop, done chan struct{}
}

var (
	createCurtainWindow    = user32.NewProc("CreateWindowExW")
	destroyCurtainWindow   = user32.NewProc("DestroyWindow")
	setCurtainAlpha        = user32.NewProc("SetLayeredWindowAttributes")
	setCurtainAffinity     = user32.NewProc("SetWindowDisplayAffinity")
	registerExitKey        = user32.NewProc("RegisterHotKey")
	unregisterExitKey      = user32.NewProc("UnregisterHotKey")
	peekCurtainMessage     = user32.NewProc("PeekMessageW")
	dispatchCurtainMessage = user32.NewProc("DispatchMessageW")
)

func (*winProvider) PrivacyAvailable() bool {
	// Earlier Windows versions turn EXCLUDEFROMCAPTURE into a black captured frame.
	return windows.RtlGetVersion().BuildNumber >= 19041 && setCurtainAffinity.Find() == nil
}

func (p *winProvider) ShowPrivacyCurtain(onExit func()) error {
	if !p.PrivacyAvailable() {
		return errors.New("请升级到 Windows 10 2004 或更新版本。")
	}
	c := &p.curtain
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done != nil {
		select {
		case <-c.done:
		default:
			return nil
		}
	}
	stop, done := make(chan struct{}), make(chan struct{})
	c.stop, c.done = stop, done
	ready := make(chan error, 1)
	go func() {
		local := runCurtain(stop, ready)
		close(done)
		if local {
			onExit()
		}
	}()
	return <-ready
}

func (p *winProvider) HidePrivacyCurtain() {
	c := &p.curtain
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done != nil {
		close(c.stop)
		<-c.done
		c.stop, c.done = nil, nil
	}
}

func curtainWindow(r winRect) uintptr {
	const (
		topmostTool        = 0x8 | 0x80
		layeredPassThrough = 0x80000 | 0x20 | 0x08000000           // layered, transparent, noactivate
		popupBlack         = 0x80000000 | 0x4                      // WS_POPUP, SS_BLACKRECT
		childLabel         = 0x40000000 | 0x10000000 | 0x1 | 0x200 // child, visible, centered
	)
	class, _ := windows.UTF16PtrFromString("STATIC")
	w, h := uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top)
	hwnd, _, _ := createCurtainWindow.Call(topmostTool|layeredPassThrough, uintptr(unsafe.Pointer(class)), 0,
		popupBlack, uintptr(r.Left), uintptr(r.Top), w, h, 0, 0, 0, 0)
	if hwnd == 0 {
		return 0
	}
	// Do not show even a single frame until the capture exclusion succeeds.
	alpha, _, _ := setCurtainAlpha.Call(hwnd, 0, 255, 2)
	excluded, _, _ := setCurtainAffinity.Call(hwnd, 0x11)
	text, _ := windows.UTF16PtrFromString("SnowRemote  ·  隐私屏 / Privacy screen  ·  Ctrl + Shift + F11 退出 / Exit")
	label, _, _ := createCurtainWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(text)),
		childLabel, 0, 0, w, 48, hwnd, 0, 0, 0)
	if alpha == 0 || excluded == 0 || label == 0 {
		destroyCurtainWindow.Call(hwnd)
		return 0
	}
	return hwnd
}

func destroyCurtains(windows []uintptr) {
	for _, hwnd := range windows {
		destroyCurtainWindow.Call(hwnd)
	}
}

func curtainRects() []winRect {
	var rects []winRect
	for _, m := range rawMonitors() {
		rects = append(rects, m.rect)
	}
	return rects
}

// Replace all monitors together, including after rotation or hot-plug.
func showCurtains(rects []winRect) []uintptr {
	var handles []uintptr
	for _, r := range rects {
		hwnd := curtainWindow(r)
		if hwnd == 0 {
			destroyCurtains(handles)
			return nil
		}
		handles = append(handles, hwnd)
	}
	for _, hwnd := range handles {
		// HWND_TOPMOST, SWP_SHOWWINDOW | NOACTIVATE | NOMOVE | NOSIZE
		if ok, _, _ := pSetWindowPos.Call(hwnd, ^uintptr(0), 0, 0, 0, 0, 0x53); ok == 0 {
			destroyCurtains(handles)
			return nil
		}
	}
	return handles
}

func runCurtain(stop <-chan struct{}, ready chan<- error) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if ok, _, _ := registerExitKey.Call(0, 1, 0x4006, 0x7A); ok == 0 { // Ctrl+Shift+F11, no repeat
		ready <- errors.New("本机退出快捷键 Ctrl+Shift+F11 不可用。")
		return false
	}
	defer unregisterExitKey.Call(0, 1)
	rects := curtainRects()
	handles := showCurtains(rects)
	if len(handles) == 0 {
		ready <- errors.New("Windows 无法遮盖所有显示器。")
		return false
	}
	defer func() { destroyCurtains(handles) }()
	ready <- nil
	tick := time.NewTicker(32 * time.Millisecond)
	defer tick.Stop()
	var msg struct {
		hwnd           uintptr
		id             uint32
		wParam, lParam uintptr
		time           uint32
		x, y           int32
		private        uint32
	}
	for {
		select {
		case <-stop:
			return false
		case <-tick.C:
		}
		changed := false
		for {
			if ok, _, _ := peekCurtainMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1); ok == 0 {
				break
			}
			switch msg.id {
			case 0x0312, 0x0010, 0x0012: // WM_HOTKEY, WM_CLOSE, WM_QUIT
				return true
			case 0x007E: // WM_DISPLAYCHANGE
				changed = true
			}
			dispatchCurtainMessage.Call(uintptr(unsafe.Pointer(&msg)))
		}
		if changed {
			if next := curtainRects(); !slices.Equal(next, rects) {
				replacement := showCurtains(next)
				if len(replacement) == 0 {
					return true
				}
				destroyCurtains(handles)
				handles, rects = replacement, next
			}
		}
	}
}
