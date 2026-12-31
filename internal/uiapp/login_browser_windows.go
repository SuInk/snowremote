package uiapp

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func init() { launchSignInBrowser = windowsSignInBrowser }

// The browser handler may use COM or DDE. Give it a single-threaded apartment
// and wait for the shell handoff before the worker releases its thread.
func windowsSignInBrowser(raw string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err != nil && err != syscall.Errno(1) { // S_FALSE also requires CoUninitialize
		return err
	}
	defer windows.CoUninitialize()
	file, err := windows.UTF16PtrFromString(raw)
	if err != nil {
		return err
	}
	type shellExecuteInfo struct {
		size, mask                        uint32
		hwnd                              windows.HWND
		verb, file, parameters, directory *uint16
		show                              int32
		instance, items                   uintptr
		class                             *uint16
		key                               uintptr
		hotkey                            uint32
		icon                              uintptr
		process                           windows.Handle
	}
	const noAsync, noUI = 0x100, 0x400
	info := shellExecuteInfo{mask: noAsync | noUI, file: file, show: windows.SW_SHOWNORMAL}
	info.size = uint32(unsafe.Sizeof(info))
	execute := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	if ok, _, err := execute.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		return err
	}
	return nil
}
