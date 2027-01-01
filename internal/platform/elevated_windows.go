package platform

import (
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"anyremote/internal/protocol"
)

// Windows drops the mouse and keys an app sends, wherever they go, while the window in front runs with
// more rights than the app (UIPI): as administrator, usually. The picture goes on as if nothing were
// wrong, so the computer says it.

const integrityHigh = 0x3000 // SECURITY_MANDATORY_HIGH_RID: as administrator

// inputBlock is the window that was last seen to block the input.
type inputBlock struct {
	mu     sync.Mutex
	hwnd   uintptr
	name   string
	recent string
	until  time.Time
}

var pWindowFromPoint = user32.NewProc("WindowFromPoint")

func windowAtPoint(x, y int) uintptr {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		h, _, _ := pWindowFromPoint.Call(uintptr(x), uintptr(y))
		return h
	}
	h, _, _ := pWindowFromPoint.Call(uintptr(uint64(uint32(x)) | uint64(uint32(y))<<32))
	return h
}

func checksInputTarget(kind protocol.InputEventKind) bool {
	switch kind {
	case protocol.InputMouseDown, protocol.InputKeyDown, protocol.InputKeyShortcut, protocol.InputIMEText, protocol.InputMouseScroll:
		return true
	}
	return false
}

// A background elevated window may never take focus. Check it before a
// click, since even an accepted SendInput need not reach its destination.
func blockedTarget(ev protocol.InputEvent, x, y int) string {
	var target uintptr
	if ev.WindowID != 0 && !protocol.IsDisplayStream(ev.WindowID) {
		target = uintptr(ev.WindowID)
	} else if ev.Kind == protocol.InputMouseDown || ev.Kind == protocol.InputMouseScroll {
		target = windowAtPoint(x, y)
	}
	if name := blockingWindow(target); name != "" {
		return name
	}
	fg, _, _ := pGetForegroundWindow.Call()
	if fg != target {
		return blockingWindow(fg)
	}
	return ""
}

// Hold a rejected click long enough to survive the next snapshot, even if
// focus didn't change. Never overwrite its name with a failed button release.
func (p *winProvider) inputResult(kind protocol.InputEventKind, input *inputAttempt, name string) error {
	if input.loginOnly || kind == protocol.InputMouseMove || kind == protocol.InputMouseDrag {
		return nil
	}
	b := &p.block
	b.mu.Lock()
	defer b.mu.Unlock()
	if name == "" && input.failed {
		name = "?"
		if !checksInputTarget(kind) && b.recent != "" && time.Now().Before(b.until) {
			name = b.recent
		}
	}
	if name != "" {
		b.recent, b.until = name, time.Now().Add(5*time.Second)
		return ErrInputBlocked
	}
	if checksInputTarget(kind) {
		b.recent = ""
	}
	return nil
}

// Prefer an actual rejected input over the foreground heuristic. A foreground
// window keeps the name first seen so a changing title cannot spam clients.
func (p *winProvider) InputBlockedBy() string {
	fg, _, _ := pGetForegroundWindow.Call()
	p.block.mu.Lock()
	defer p.block.mu.Unlock()
	up := adminInput.up()
	if p.block.recent != "" && time.Now().Before(p.block.until) && (!up || p.block.recent == "?") {
		return p.block.recent
	}
	p.block.recent = ""
	if fg == 0 || up {
		p.block.hwnd = 0
		return ""
	}
	if fg == p.block.hwnd {
		return p.block.name
	}
	p.block.hwnd, p.block.name = 0, ""
	if name := blockingWindow(fg); name != "" {
		p.block.hwnd, p.block.name = fg, name
	}
	return p.block.name
}

func blockingWindow(fg uintptr) string {
	if fg == 0 {
		return ""
	}
	var pid uint32
	pGetWindowThreadProcessId.Call(fg, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == windows.GetCurrentProcessId() || !outranks(pid) {
		return ""
	}
	name := windowText(windows.HWND(fg))
	if name == "" {
		name = appNameOf(processPath(pid))
	}
	if name == "" {
		name = "?"
	}
	return name
}

// outranks is whether a process runs with more rights than this one.
func outranks(pid uint32) bool {
	own, ok := integrityOf(windows.GetCurrentProcessToken())
	if !ok {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false // can't tell
	}
	defer windows.CloseHandle(h)
	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		// An administrator's process shows its token to nobody below.
		return err == windows.ERROR_ACCESS_DENIED && own < integrityHigh
	}
	defer tok.Close()
	its, ok := integrityOf(tok)
	return ok && its > own
}

// integrityOf is a token's integrity level, the RID that ends its label.
func integrityOf(tok windows.Token) (uint32, bool) {
	var buf [128]byte
	var n uint32
	if windows.GetTokenInformation(tok, windows.TokenIntegrityLevel, &buf[0], uint32(len(buf)), &n) != nil {
		return 0, false
	}
	sid := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buf[0])).Label.Sid
	if sid == nil || sid.SubAuthorityCount() == 0 {
		return 0, false
	}
	return sid.SubAuthority(uint32(sid.SubAuthorityCount() - 1)), true
}
