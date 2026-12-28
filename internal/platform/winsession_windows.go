package platform

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	errSessionDisconnected      = errors.New("Windows 会话已断开，请使用同一账号登录本机或重新连接 RDP")
	pWTSQuerySessionInformation = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSQuerySessionInformationW")
	desktopSession              winSessionCache
)

// WTS_CURRENT_SERVER_HANDLE and WTS_CURRENT_SESSION always refer to this
// process's session, even when a different user is at the physical console.
func wtsValue[T uint16 | uint32](class uintptr) (T, bool) {
	var data *T
	var size uint32
	ok, _, _ := pWTSQuerySessionInformation.Call(0, 0xffffffff, class,
		uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || data == nil {
		return 0, false
	}
	defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(data)))
	if uintptr(size) < unsafe.Sizeof(*data) {
		return 0, false
	}
	return *data, true
}

func queryAttachment() winAttachment {
	const wtsConnectState, wtsClientProtocolType = 8, 16
	state, ok := wtsValue[uint32](wtsConnectState)
	if !ok {
		return winUnknown
	}
	switch state {
	case windows.WTSDisconnected:
		return winDisconnected
	case windows.WTSActive:
		if protocol, ok := wtsValue[uint16](wtsClientProtocolType); ok && protocol == 2 {
			return winRDP
		}
		// WTSActive alone is enough to resume capture. The handoff button
		// additionally requires a positive identification of RDP.
		return winLocal
	}
	return winUnknown
}

func currentSession() winSession {
	return desktopSession.current(time.Now(), queryAttachment)
}

func ActiveRDP() bool { return currentSession().attachment == winRDP }

// ReturnToConsole is only called after the local settings confirmation.
// Recheck without the cache. Never accept a target ID from the caller.
func ReturnToConsole() error {
	id := ownSession()
	if id == 0 || queryAttachment() != winRDP {
		return errors.New("no active RDP session")
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	code, err := runElevated(filepath.Join(dir, "tscon.exe"), fmt.Sprintf("%d /dest:console", id))
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("tscon: %d", code)
	}
	return nil
}
