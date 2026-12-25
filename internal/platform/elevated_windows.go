package platform

import (
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows drops the mouse and keys an app sends, wherever they go, while the window in front runs with
// more rights than the app (UIPI): as administrator, usually. The picture goes on as if nothing were
// wrong, so the computer says it.

const integrityHigh = 0x3000 // SECURITY_MANDATORY_HIGH_RID: as administrator

// inputBlock is the window that was last seen to block the input.
type inputBlock struct {
	mu   sync.Mutex
	hwnd uintptr
	name string
}

// InputBlockedBy is the name of the window in front when it takes none of the input sent here, "" when
// it does, or when the admin helper sends it (admincontrol_windows.go). A window keeps the name it was
// first seen with: titles that count or tick aren't news.
func (p *winProvider) InputBlockedBy() string {
	fg, _, _ := pGetForegroundWindow.Call()
	p.block.mu.Lock()
	defer p.block.mu.Unlock()
	if fg == 0 || adminInput.up() {
		p.block.hwnd = 0
		return ""
	}
	if fg == p.block.hwnd {
		return p.block.name
	}
	p.block.hwnd, p.block.name = 0, ""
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
	p.block.hwnd, p.block.name = fg, name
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
