package platform

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"

	"anyremote/internal/protocol"
)

// The helper (admincontrol_windows.go) listens on a pipe only its user can open, and answers only the
// app it was turned on for. It can move the pointer, press keys, take the picture of the screen and
// move windows: nothing that runs a program or reads a file.
//
// A message is its length, an operation and its arguments; an answer its length, 0 or 1 for a failure,
// and the result. Both ends are the same build or agree on adminProtocol, so structs go as they are.

const adminProtocol = 1

const (
	adminHello        = iota + 1
	adminCursor       // x, y int32
	adminSend         // INPUTs
	adminGrab         // x, y, w, h, cursor int32; the answer is BGRX
	adminFront        // a window
	adminPlace        // a window, x, y, w, h, how int32
	adminShow         // a window, a command int32
	adminPlacement    // a window, a winPlacement
	adminLoginDisplay // console helper only: primary monitor x, y, w, h
)

const (
	adminMaxAsk  = 1 << 16
	adminMaxSide = 16384
)

func adminPipe(session uint32) string { return fmt.Sprintf(`\\.\pipe\SnowRemoteAdmin-%d`, session) }

func ownSession() uint32 {
	var id uint32
	_ = windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &id)
	return id
}

func writeAdmin(w io.Writer, tag byte, parts ...[]byte) error {
	n := 1
	for _, p := range parts {
		n += len(p)
	}
	b := make([]byte, 5, 5+min(n, adminMaxAsk))
	binary.LittleEndian.PutUint32(b, uint32(n))
	b[4] = tag
	for _, p := range parts {
		if len(p) > adminMaxAsk { // a picture: not copied again
			if _, err := w.Write(b); err != nil {
				return err
			}
			b = b[:0]
			if _, err := w.Write(p); err != nil {
				return err
			}
			continue
		}
		b = append(b, p...)
	}
	if len(b) == 0 {
		return nil
	}
	_, err := w.Write(b)
	return err
}

func readAdmin(r io.Reader, limit int) (tag byte, body []byte, err error) {
	var h [5]byte
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := int(binary.LittleEndian.Uint32(h[:]))
	if n < 1 || n > limit {
		return 0, nil, errors.New("message size")
	}
	body = make([]byte, n-1)
	_, err = io.ReadFull(r, body)
	return h[4], body, err
}

func adminInts(v ...int) []byte {
	b := make([]byte, 0, 4*len(v))
	for _, i := range v {
		b = binary.LittleEndian.AppendUint32(b, uint32(int32(i)))
	}
	return b
}

// readInts reads n int32s and what follows them.
func readInts(b []byte, n int) (v []int, rest []byte, ok bool) {
	if len(b) < 4*n {
		return nil, nil, false
	}
	for i := range n {
		v = append(v, int(int32(binary.LittleEndian.Uint32(b[4*i:]))))
	}
	return v, b[4*n:], true
}

func adminWindow(h uintptr) []byte { return binary.LittleEndian.AppendUint64(nil, uint64(h)) }

// ---- the helper ----

func runAdminHelper(sid, app string, source uint32) error {
	if pSetProcessDpiAwarenessContext.Find() == nil {
		pSetProcessDpiAwarenessContext.Call(^uintptr(3)) // as NewProvider: both ends count pixels alike
	}
	if _, err := windows.StringToSid(sid); err != nil {
		return err
	}
	session := ownSession()
	pipe, clientSession := adminPipe(session), session
	var login *loginRoute
	if source != 0 {
		pipe, clientSession = loginPipe(source), source
		login = &loginRoute{source, session, sid, app}
	}
	l, err := winio.ListenPipe(pipe, &winio.PipeConfig{
		// Only the system and this user, and no program below the ordinary rights (a browser's page).
		SecurityDescriptor: fmt.Sprintf("O:SYD:P(A;;GA;;;SY)(A;;0x%x;;;%s)S:(ML;;NW;;;ME)", adminPipeUse, sid),
		InputBufferSize:    1 << 16, OutputBufferSize: 1 << 20,
	})
	if err != nil {
		return err
	}
	for {
		conn, err := l.Accept()
		if err != nil {
			return err
		}
		if !adminClient(conn, sid, app, clientSession) {
			conn.Close()
			continue
		}
		go serveAdmin(conn, login)
	}
}

// adminClient is whether the other end of a pipe is the registered app in the authorized source session.
func adminClient(conn net.Conn, sid, app string, source uint32) bool {
	f, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return false
	}
	var pid, session uint32
	if windows.GetNamedPipeClientProcessId(windows.Handle(f.Fd()), &pid) != nil ||
		windows.ProcessIdToSessionId(pid, &session) != nil || session != source {
		return false
	}
	// Check the process owner too. The pipe ACL by itself only checks the
	// credentials used to open the pipe, which can be impersonated.
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(process)
	var token windows.Token
	if windows.OpenProcessToken(process, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	return err == nil && user.User.Sid.String() == sid && strings.EqualFold(processImagePath(process), app)
}

func serveAdmin(conn net.Conn, login *loginRoute) {
	defer conn.Close()
	runtime.LockOSThread() // for good: a desktop belongs to a thread, which ends with this
	var desk adminDesk
	defer desk.close()
	for {
		op, ask, err := readAdmin(conn, adminMaxAsk)
		if err != nil {
			return
		}
		var out []byte
		var ok bool
		if login != nil {
			out, ok = login.request(op, ask)
		} else {
			desk.follow()
			out, ok = doAdmin(op, ask)
		}
		tag := byte(0)
		if !ok {
			tag = 1
		}
		if writeAdmin(conn, tag, out) != nil {
			return
		}
	}
}

func doAdmin(op byte, ask []byte) (out []byte, ok bool) {
	var hwnd uintptr
	switch op {
	case adminFront, adminPlace, adminShow, adminPlacement:
		if len(ask) < 8 {
			return nil, false
		}
		hwnd = uintptr(binary.LittleEndian.Uint64(ask))
		ask = ask[8:]
		if v, _, _ := pIsWindow.Call(hwnd); v == 0 {
			return nil, false
		}
	}
	switch op {
	case adminHello:
		return adminInts(adminProtocol), true
	case adminCursor:
		v, _, ok := readInts(ask, 2)
		if !ok {
			return nil, false
		}
		r, _, _ := pSetCursorPos.Call(uintptr(v[0]), uintptr(v[1]))
		return nil, r != 0
	case adminSend:
		size := int(unsafe.Sizeof(mouseINPUT{}))
		n := len(ask) / size
		if n == 0 || len(ask)%size != 0 {
			return nil, false
		}
		in := make([]mouseINPUT, n) // aligned, which ask may not be
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&in[0])), len(ask)), ask)
		r, _, _ := pSendInput.Call(uintptr(n), uintptr(unsafe.Pointer(&in[0])), uintptr(size))
		return nil, int(r) == n
	case adminGrab:
		v, _, ok := readInts(ask, 5)
		if !ok || v[2] < 1 || v[3] < 1 || v[2] > adminMaxSide || v[3] > adminMaxSide {
			return nil, false
		}
		pix, err := grab(protocol.DisplayStreamFlag|1, v[0], v[1], v[2], v[3], v[4] != 0)
		return pix, err == nil
	case adminFront:
		return nil, toFront(hwnd)
	case adminPlace:
		v, _, ok := readInts(ask, 5)
		if !ok {
			return nil, false
		}
		r, _, _ := pSetWindowPos.Call(hwnd, 0, uintptr(v[0]), uintptr(v[1]), uintptr(v[2]), uintptr(v[3]), uintptr(v[4]))
		return nil, r != 0
	case adminShow:
		v, _, ok := readInts(ask, 1)
		if !ok {
			return nil, false
		}
		pShowWindowAsync.Call(hwnd, uintptr(v[0]))
		return nil, true
	case adminPlacement:
		var p winPlacement
		if len(ask) != int(unsafe.Sizeof(p)) {
			return nil, false
		}
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&p)), len(ask)), ask)
		r, _, _ := pSetWindowPlacement.Call(hwnd, uintptr(unsafe.Pointer(&p)))
		return nil, r != 0
	}
	return nil, false
}

var pSetThreadDesktop = user32.NewProc("SetThreadDesktop")

// adminDesk keeps its thread on the desktop that takes the input: the user's, or the secure one while
// Windows asks or the screen is locked.
type adminDesk struct {
	handle uintptr
	name   string
}

func (d *adminDesk) follow() {
	const all = 0x10000000 // GENERIC_ALL
	h, _, _ := pOpenInputDesktop.Call(0, 0, all)
	if h == 0 {
		return
	}
	name := desktopName(h)
	if d.handle != 0 && name == d.name {
		pCloseDesktop.Call(h)
		return
	}
	if ok, _, _ := pSetThreadDesktop.Call(h); ok == 0 {
		pCloseDesktop.Call(h)
		return
	}
	d.close()
	d.handle, d.name = h, name
}

func (d *adminDesk) close() {
	if d.handle != 0 {
		pCloseDesktop.Call(d.handle)
		d.handle = 0
	}
}

func desktopName(h uintptr) string {
	const uoiName = 2
	var buf [128]uint16
	var needed uint32
	if ok, _, _ := pGetUserObjectInformationW.Call(h, uoiName, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2), uintptr(unsafe.Pointer(&needed))); ok == 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

// ---- the app's end ----

// adminLink is a connection to the helper, made when it is first needed and again when it broke.
type adminLink struct {
	loginOnly bool // dedicated Winlogon pipe, never fall back to local input
	mu        sync.Mutex
	conn      net.Conn
	next      time.Time // not tried again before
	last      time.Time // the helper answered
}

// Two, so that a picture under way doesn't hold up the pointer.
var adminInput, adminPicture adminLink

// adminPipeUse is reading and writing a pipe without the right to make another end of it.
const adminPipeUse = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE&^windows.FILE_APPEND_DATA

const adminRetry = 2 * time.Second

// up is whether the helper is there, within the last second.
func (l *adminLink) up() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn != nil && time.Since(l.last) > time.Second {
		l.ask(adminHello, nil) // drops a dead one
	}
	return l.dial()
}

func (l *adminLink) dial() bool {
	if l.conn != nil {
		return true
	}
	if time.Now().Before(l.next) {
		return false
	}
	l.next = time.Now().Add(adminRetry)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	pipe := adminPipe(ownSession())
	if l.loginOnly {
		pipe = loginPipe(ownSession())
		// The login helper is created on demand, usually just after the
		// first probe. Retry as soon as the session cache is refreshed.
		l.next = time.Now().Add(sessionPoll)
	}
	conn, err := winio.DialPipeAccess(ctx, pipe, adminPipeUse)
	if err != nil {
		return false
	}
	if !systemPipe(conn) {
		conn.Close()
		return false
	}
	l.conn = conn
	if v, ok := l.ask(adminHello, nil); ok {
		if n, _, ok := readInts(v, 1); ok && n[0] == adminProtocol {
			return true
		}
	}
	l.drop()
	return false
}

// systemPipe is whether the system made the pipe, not a program that took its name first.
func systemPipe(conn net.Conn) bool {
	f, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return false
	}
	sd, err := windows.GetSecurityInfo(windows.Handle(f.Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	return err == nil && owner != nil && owner.IsWellKnown(windows.WinLocalSystemSid)
}

func (l *adminLink) drop() {
	if l.conn != nil {
		l.conn.Close()
		l.conn = nil
	}
}

func (l *adminLink) ask(op byte, body []byte) ([]byte, bool) {
	_ = l.conn.SetDeadline(time.Now().Add(3 * time.Second))
	if err := writeAdmin(l.conn, op, body); err != nil {
		l.drop()
		return nil, false
	}
	tag, out, err := readAdmin(l.conn, adminMaxSide*adminMaxSide*4+1)
	if err != nil {
		l.drop()
		return nil, false
	}
	l.last = time.Now()
	return out, tag == 0
}

// do has the helper do something. there is false without one: the app then does what it can itself.
func (l *adminLink) do(op byte, parts ...[]byte) (out []byte, ok, there bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.dial() {
		return nil, false, false
	}
	var body []byte
	for _, p := range parts {
		body = append(body, p...)
	}
	out, ok = l.ask(op, body)
	return out, ok, l.conn != nil
}

// ---- what the rest of the package calls ----

// playInput sends INPUTs, n of size bytes at p.
func (l *adminLink) playInput(p unsafe.Pointer, n int, size uintptr) bool {
	if _, ok, there := l.do(adminSend, unsafe.Slice((*byte)(p), n*int(size))); there {
		return ok
	}
	if l.loginOnly {
		return false
	}
	sent, _, _ := pSendInput.Call(uintptr(n), uintptr(p), size)
	return sent == uintptr(n)
}

func (l *adminLink) setCursor(x, y int) bool {
	if _, ok, there := l.do(adminCursor, adminInts(x, y)); there {
		return ok
	}
	if l.loginOnly {
		return false
	}
	moved, _, _ := pSetCursorPos.Call(uintptr(x), uintptr(y))
	return moved != 0
}

// bringToFront restores a minimized window and gives it the foreground.
func bringToFront(h uintptr) bool {
	if _, ok, there := adminInput.do(adminFront, adminWindow(h)); there {
		return ok
	}
	return toFront(h)
}

// toFront is bringToFront done here. Windows lets a background process take the foreground only right
// after input, so an Alt tap comes first.
func toFront(h uintptr) bool {
	if m, _, _ := pIsIconic.Call(h); m != 0 {
		pShowWindow.Call(h, 9) // SW_RESTORE
	}
	if fg, _, _ := pGetForegroundWindow.Call(); fg == h {
		return true
	}
	in := [2]keybdINPUT{{Type: 1, Ki: keybdInput{Vk: vkMenu}}, {Type: 1, Ki: keybdInput{Vk: vkMenu, Flags: 0x2}}}
	pSendInput.Call(2, uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	ok, _, _ := pSetForegroundWindow.Call(h)
	return ok != 0
}

func placeWindow(h uintptr, x, y, w, hgt int, how uintptr) bool {
	if _, ok, there := adminInput.do(adminPlace, adminWindow(h), adminInts(x, y, w, hgt, int(how))); there {
		return ok
	}
	ok, _, _ := pSetWindowPos.Call(h, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(hgt), how)
	return ok != 0
}

func showWindow(h uintptr, cmd int) {
	if _, _, there := adminInput.do(adminShow, adminWindow(h), adminInts(cmd)); !there {
		pShowWindowAsync.Call(h, uintptr(cmd))
	}
}

func setPlacement(h uintptr, p *winPlacement) bool {
	if _, ok, there := adminInput.do(adminPlacement, adminWindow(h), unsafe.Slice((*byte)(unsafe.Pointer(p)), unsafe.Sizeof(*p))); there {
		return ok
	}
	ok, _, _ := pSetWindowPlacement.Call(h, uintptr(unsafe.Pointer(p)))
	return ok != 0
}

// grabSecure is grab of the secure desktop, which only the helper sees.
func (l *adminLink) grabSecure(x, y, w, h int, showCursor bool) ([]byte, error) {
	cur := 0
	if showCursor {
		cur = 1
	}
	pix, ok, there := l.do(adminGrab, adminInts(x, y, w, h, cur))
	if !ok || len(pix) != w*h*4 {
		// A broken pipe is expected while the supervisor changes helpers.
		// Back off only if a live helper actually rejected the capture.
		if l.loginOnly && there {
			loginRetryAfter.Store(time.Now().Add(5 * time.Second).UnixMilli())
		}
		return nil, errors.New("截不到 Windows 的确认框或锁屏")
	}
	return pix, nil
}

// secureDesktop is whether Windows shows its own desktop instead of the user's: it asks whether to
// run something as administrator, or the screen is locked.
func secureDesktop() bool {
	const desktopSwitchDesktop = 0x0100
	h, _, _ := pOpenInputDesktop.Call(0, 0, desktopSwitchDesktop)
	if h == 0 {
		return true
	}
	defer pCloseDesktop.Call(h)
	return strings.EqualFold(desktopName(h), "Winlogon")
}

// secureShown is whether that desktop is up and can be shown and used.
func secureShown() bool { return secureDesktop() && adminPicture.up() }
