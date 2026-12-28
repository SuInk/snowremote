package platform

import (
	"encoding/binary"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type adminSession struct {
	sid   string
	state uint32
}

func sessionSID(id uint32) string {
	var tok windows.Token
	if id == 0 || windows.WTSQueryUserToken(id, &tok) != nil {
		return ""
	}
	defer tok.Close()
	u, err := tok.GetTokenUser()
	if err != nil {
		return ""
	}
	return u.User.Sid.String()
}

// The registry entry is written by the elevated installer. An upgrade by a
// different user must not opt older registrations into cross-session access.
func loginAuthorized(sid, app string) bool {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, adminKey+`\`+sid, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	version, _, err := key.GetIntegerValue("Protocol")
	if err != nil || version != adminVersion {
		return false
	}
	path, _, err := key.GetStringValue("App")
	return err == nil && app != "" && strings.EqualFold(path, app)
}

func emptyConsole(id uint32) bool {
	if id == 0 || id == wtsCurrent || id != windows.WTSGetActiveConsoleSessionId() {
		return false
	}
	state, ok := wtsValue[uint32](id, wtsConnectState)
	if !ok || state != windows.WTSConnected {
		return false
	}
	// Access denied or an unavailable service doesn't mean "nobody logged in".
	var tok windows.Token
	err := windows.WTSQueryUserToken(id, &tok)
	if err == nil {
		tok.Close()
	}
	return err == windows.ERROR_NO_TOKEN
}

func (k *adminKeeper) stopLogin() {
	if k.loginProcess != 0 {
		_ = windows.TerminateProcess(k.loginProcess, 0)
		_, _ = windows.WaitForSingleObject(k.loginProcess, 2000)
		windows.CloseHandle(k.loginProcess)
		k.loginProcess = 0
	}
	k.login = loginRoute{}
}

// Called on session changes and on the service timer. The normal, same-session
// helpers stay in place so they can take over immediately after sign-in.
func (k *adminKeeper) keepLogin(sessions map[uint32]adminSession, users map[string]string) {
	rdp := make(map[uint32]string)
	var eligible []loginCandidate
	for id, s := range sessions {
		app := users[s.sid]
		if app == "" {
			continue
		}
		proto, ok := wtsValue[uint16](id, wtsClientProtocolType)
		remote := ok && proto == 2
		if s.state != windows.WTSActive || !ok {
			remote = remote || k.rdp[id] == s.sid
		}
		if remote {
			rdp[id] = s.sid
		}
		if s.state == windows.WTSDisconnected && loginAuthorized(s.sid, app) {
			eligible = append(eligible, loginCandidate{id, s.sid, app, remote})
		}
	}
	k.rdp = rdp
	next := chooseLoginRoute(windows.WTSGetActiveConsoleSessionId(), eligible)
	if next.source != 0 && !emptyConsole(next.console) {
		next = loginRoute{}
	}
	if k.loginProcess != 0 {
		if state, err := windows.WaitForSingleObject(k.loginProcess, 0); err == nil && state == uint32(windows.WAIT_TIMEOUT) && k.login == next {
			return
		}
		k.stopLogin()
	}
	if next.source == 0 || k.job == 0 {
		return
	}
	process, err := startAdminHelper(next.console, next.sid, next.app, next.source)
	if err != nil {
		return
	}
	k.login, k.loginProcess = next, process
	if windows.AssignProcessToJobObject(k.job, process) != nil {
		k.stopLogin()
	}
}

func loginPipe(source uint32) string { return fmt.Sprintf(`\\.\pipe\AnyRemoteLogin-%d`, source) }

var (
	loginRetryAfter atomic.Int64
	loginProbe      = adminLink{loginOnly: true}
	loginPicture    = adminLink{loginOnly: true}
	loginInput      = adminLink{loginOnly: true}
)

func probeConsoleLogin() loginDisplay {
	if time.Now().UnixMilli() < loginRetryAfter.Load() {
		return loginDisplay{}
	}
	body, ok, _ := loginProbe.do(adminLoginDisplay)
	if ok {
		if v, _, ok := readInts(body, 4); ok {
			return loginDisplay{v[0], v[1], v[2], v[3]}
		}
	}
	return loginDisplay{}
}

var pGetThreadDesktop = user32.NewProc("GetThreadDesktop")

// This helper starts on Winlogon and never follows the input desktop onto
// Default. Winlogon alone is insufficient: it can also display another
// user's lock screen or UAC prompt. Require an empty console on each call.
func (r loginRoute) ready() bool {
	state, ok := wtsValue[uint32](r.source, wtsConnectState)
	if !ok || state != windows.WTSDisconnected || !emptyConsole(r.console) ||
		sessionSID(r.source) != r.sid || !loginAuthorized(r.sid, r.app) {
		return false
	}
	thread, _, _ := pGetThreadDesktop.Call(uintptr(windows.GetCurrentThreadId()))
	if thread == 0 || !strings.EqualFold(desktopName(thread), "Winlogon") {
		return false
	}
	const readObjects = 1
	input, _, _ := pOpenInputDesktop.Call(0, 0, readObjects)
	if input == 0 {
		return false
	}
	defer pCloseDesktop.Call(input)
	return strings.EqualFold(desktopName(input), "Winlogon")
}

func (r loginRoute) request(op byte, ask []byte) ([]byte, bool) {
	if !r.ready() {
		return nil, false
	}
	switch op {
	case adminHello:
		return doAdmin(op, ask)
	case adminSend:
		if !loginInputAllowed(ask) {
			return nil, false
		}
		return doAdmin(op, ask)
	case adminLoginDisplay, adminGrab, adminCursor:
		x, y, w, h, ok := displayRect(0)
		screen := loginDisplay{x, y, w, h}
		if !ok || !screen.valid() {
			return nil, false
		}
		if op == adminLoginDisplay {
			return adminInts(x, y, w, h), true
		}
		if op == adminCursor {
			v, _, ok := readInts(ask, 2)
			if !ok || v[0] < x || v[0] >= x+w || v[1] < y || v[1] >= y+h {
				return nil, false
			}
			return doAdmin(op, ask)
		}
		v, _, ok := readInts(ask, 5)
		if !ok || (loginDisplay{v[0], v[1], v[2], v[3]}) != screen {
			return nil, false
		}
		out, ok := doAdmin(op, ask)
		if !ok || !r.ready() { // discard a frame spanning a session transition
			return nil, false
		}
		return out, true
	default:
		return nil, false // no window operations on the console
	}
}

// Only accept the mouse and keyboard records produced by InjectInput.
func loginInputAllowed(ask []byte) bool {
	const size = int(unsafe.Sizeof(mouseINPUT{}))
	if len(ask) == 0 || len(ask)%size != 0 || len(ask) > 64*size {
		return false
	}
	for len(ask) != 0 {
		if binary.LittleEndian.Uint32(ask) > 1 {
			return false
		}
		ask = ask[size:]
	}
	return true
}
