//go:build windows

package winmic

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The notice keeps clean-tree Windows development builds possible before
// the offline driver is staged. Release builds run cmd/prepare first.
//
//go:embed bundle/*
var payload embed.FS

func Bundled() bool {
	f, err := payload.Open("bundle/" + Name)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// The standard driver's INF registers this same service on x64 and ARM64.
// It may exist before the reboot that exposes the two audio endpoints.
func Installed() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\VBAudioVACMME`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

func StartSetup() error {
	if Installed() {
		return nil
	}
	data, err := payload.ReadFile("bundle/" + Name)
	if err != nil {
		return err
	}
	dir, err := unpack(data)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path, err := windows.UTF16PtrFromString(filepath.Join(dir, Installer))
	if err != nil {
		return err
	}
	cwd, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	lock, err := windows.CreateFile(path, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(lock)
	if err = verifySignature(path); err != nil {
		return fmt.Errorf("Windows Authenticode: %w", err)
	}
	if Installed() {
		return nil
	}
	return runInstaller(path, cwd)
}

func verifySignature(path *uint16) error {
	file := windows.WinTrustFileInfo{Size: uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})), FilePath: path}
	data := windows.WinTrustData{
		Size: uint32(unsafe.Sizeof(windows.WinTrustData{})), UIChoice: windows.WTD_UI_NONE,
		UnionChoice: windows.WTD_CHOICE_FILE, StateAction: windows.WTD_STATEACTION_VERIFY,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&file),
	}
	err := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	data.StateAction = windows.WTD_STATEACTION_CLOSE
	_ = windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, &data)
	return err
}

// SHELLEXECUTEINFOW, with a process handle to keep all original setup files
// available until the vendor's interactive installer has actually exited.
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

func runInstaller(path, dir *uint16) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err != nil && !errors.Is(err, windows.Errno(1)) {
		return err
	}
	defer windows.CoUninitialize()
	const (
		keepProcess = 0x40
		synchronous = 0x100
	)
	verb, _ := windows.UTF16PtrFromString("runas")
	info := shellExecuteInfo{size: uint32(unsafe.Sizeof(shellExecuteInfo{})), mask: keepProcess | synchronous, verb: verb, file: path, directory: dir, show: windows.SW_SHOWNORMAL}
	exec := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	ok, _, err := exec.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return err
	}
	if info.process == 0 {
		return errors.New("missing Windows installer process")
	}
	defer windows.CloseHandle(info.process)
	_, err = windows.WaitForSingleObject(info.process, windows.INFINITE)
	return err
}
