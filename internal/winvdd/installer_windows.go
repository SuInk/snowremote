//go:build windows

package winvdd

import (
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The notice keeps clean-tree Windows development builds possible before
// the offline driver is staged. Release builds run cmd/prepare first.
//
//go:embed bundle/*
var payload embed.FS

const (
	vddRegKey     = `SOFTWARE\MikeTheTech\VirtualDisplayDriver`
	vddRegPathVal = "VDDPATH"
	defaultVDDDir = `C:\VirtualDisplayDriver`
	wudfSvcKey    = `SOFTWARE\Microsoft\Windows NT\CurrentVersion\WUDF\Services\MttVDD`
)

var (
	setupapi = windows.NewLazySystemDLL("setupapi.dll")
	newdev   = windows.NewLazySystemDLL("newdev.dll")

	pSetupDiGetClassDevsW              = setupapi.NewProc("SetupDiGetClassDevsW")
	pSetupDiEnumDeviceInfo             = setupapi.NewProc("SetupDiEnumDeviceInfo")
	pSetupDiGetDeviceRegistryPropertyW = setupapi.NewProc("SetupDiGetDeviceRegistryPropertyW")
	pSetupDiDestroyDeviceInfoList      = setupapi.NewProc("SetupDiDestroyDeviceInfoList")
	pSetupDiGetINFClassW               = setupapi.NewProc("SetupDiGetINFClassW")
	pSetupDiCreateDeviceInfoList       = setupapi.NewProc("SetupDiCreateDeviceInfoList")
	pSetupDiCreateDeviceInfoW          = setupapi.NewProc("SetupDiCreateDeviceInfoW")
	pSetupDiSetDeviceRegistryPropertyW = setupapi.NewProc("SetupDiSetDeviceRegistryPropertyW")
	pSetupDiCallClassInstaller         = setupapi.NewProc("SetupDiCallClassInstaller")

	pUpdateDriverForPlugAndPlayDevicesW = newdev.NewProc("UpdateDriverForPlugAndPlayDevicesW")
)

var guidDevClassDisplay = windows.GUID{
	Data1: 0x4d36e968,
	Data2: 0xe325,
	Data3: 0x11ce,
	Data4: [8]byte{0xbf, 0xc1, 0x08, 0x00, 0x2b, 0xe1, 0x03, 0x18},
}

type spDevInfoData struct {
	cbSize    uint32
	classGUID windows.GUID
	devInst   uint32
	reserved  uintptr
}

// Bundled reports whether this architecture's driver archive is embedded.
func Bundled() bool {
	a, err := AssetFor(runtime.GOARCH)
	if err != nil {
		return false
	}
	f, err := payload.Open("bundle/" + a.Name)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

// Installed reports whether the MttVDD virtual display driver is installed.
func Installed() bool {
	if deviceNodeExists() {
		return true
	}
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, wudfSvcKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

func deviceNodeExists() bool {
	const digcfPresent = 0x2
	h, _, _ := pSetupDiGetClassDevsW.Call(uintptr(unsafe.Pointer(&guidDevClassDisplay)), 0, 0, digcfPresent)
	if h == 0 || h == uintptr(windows.InvalidHandle) {
		return false
	}
	defer pSetupDiDestroyDeviceInfoList.Call(h)

	const spdrpHardwareID = 1
	var dev spDevInfoData
	dev.cbSize = uint32(unsafe.Sizeof(dev))
	buf := make([]uint16, 512)
	for i := uint32(0); ; i++ {
		ok, _, _ := pSetupDiEnumDeviceInfo.Call(h, uintptr(i), uintptr(unsafe.Pointer(&dev)))
		if ok == 0 {
			break
		}
		var req uint32
		ok, _, _ = pSetupDiGetDeviceRegistryPropertyW.Call(
			h, uintptr(unsafe.Pointer(&dev)), spdrpHardwareID, 0,
			uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2), uintptr(unsafe.Pointer(&req)),
		)
		if ok == 0 {
			continue
		}
		if multiSZContains(buf, "mttvdd") {
			return true
		}
	}
	return false
}

func multiSZContains(buf []uint16, needle string) bool {
	for i := 0; i < len(buf); {
		if buf[i] == 0 {
			break
		}
		j := i
		for j < len(buf) && buf[j] != 0 {
			j++
		}
		if strings.Contains(strings.ToLower(windows.UTF16ToString(buf[i:j])), needle) {
			return true
		}
		i = j + 1
	}
	return false
}

// StartSetup unpacks the embedded driver, verifies its signature, and launches
// an elevated copy of this executable with `-install-vdd <dir>` via UAC.
func StartSetup() error {
	if Installed() {
		return nil
	}
	a, err := AssetFor(runtime.GOARCH)
	if err != nil {
		return err
	}
	data, err := payload.ReadFile("bundle/" + a.Name)
	if err != nil {
		return err
	}
	dir, err := unpack(runtime.GOARCH, data)
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	dllPath, err := windows.UTF16PtrFromString(filepath.Join(dir, DLLName))
	if err != nil {
		return err
	}
	if err := verifySignature(dllPath); err != nil {
		return fmt.Errorf("Windows Authenticode: %w", err)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return runElevatedSelf(exe, "-install-vdd "+syscall.EscapeArg(dir))
}

// RunElevatedInstall runs inside the UAC-elevated helper process (`-install-vdd <dir>`).
func RunElevatedInstall(dir string) error {
	infPath := filepath.Join(dir, INFName)
	dllPath := filepath.Join(dir, DLLName)
	for _, p := range []string{infPath, dllPath, filepath.Join(dir, CatName)} {
		if _, err := os.Stat(p); err != nil {
			return err
		}
	}
	dllPtr, err := windows.UTF16PtrFromString(dllPath)
	if err != nil {
		return err
	}
	if err := verifySignature(dllPtr); err != nil {
		return fmt.Errorf("Windows Authenticode: %w", err)
	}
	if err := ensureSettingsXML(); err != nil {
		return err
	}
	return installDriver(infPath)
}

func ensureSettingsXML() error {
	confDir := defaultVDDDir
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, vddRegKey, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetStringValue(vddRegPathVal); err == nil && strings.TrimSpace(v) != "" {
			confDir = strings.TrimSpace(v)
		}
		k.Close()
	}
	if err := os.MkdirAll(confDir, 0o755); err != nil {
		return fmt.Errorf("create VDD config dir: %w", err)
	}
	xmlPath := filepath.Join(confDir, SettingsName)
	if _, err := os.Stat(xmlPath); os.IsNotExist(err) {
		if err := os.WriteFile(xmlPath, []byte(DefaultSettingsXML()), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", SettingsName, err)
		}
	}
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, vddRegKey, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open VDD registry key: %w", err)
	}
	defer k.Close()
	if err := k.SetStringValue(vddRegPathVal, confDir); err != nil {
		return fmt.Errorf("set VDDPATH: %w", err)
	}
	return nil
}

func installDriver(infPath string) error {
	infPtr, err := windows.UTF16PtrFromString(infPath)
	if err != nil {
		return err
	}
	hwIDPtr, err := windows.UTF16PtrFromString(HardwareID)
	if err != nil {
		return err
	}
	if !deviceNodeExists() {
		var classGUID windows.GUID
		className := make([]uint16, 64)
		ok, _, callErr := pSetupDiGetINFClassW.Call(
			uintptr(unsafe.Pointer(infPtr)),
			uintptr(unsafe.Pointer(&classGUID)),
			uintptr(unsafe.Pointer(&className[0])),
			uintptr(len(className)),
			0,
		)
		if ok == 0 {
			return fmt.Errorf("SetupDiGetINFClassW: %w", callErr)
		}
		devInfo, _, callErr := pSetupDiCreateDeviceInfoList.Call(uintptr(unsafe.Pointer(&classGUID)), 0)
		if devInfo == 0 || devInfo == uintptr(windows.InvalidHandle) {
			return fmt.Errorf("SetupDiCreateDeviceInfoList: %w", callErr)
		}
		defer pSetupDiDestroyDeviceInfoList.Call(devInfo)

		const dicdGenerateID = 1
		var dev spDevInfoData
		dev.cbSize = uint32(unsafe.Sizeof(dev))
		ok, _, callErr = pSetupDiCreateDeviceInfoW.Call(
			devInfo,
			uintptr(unsafe.Pointer(&className[0])),
			uintptr(unsafe.Pointer(&classGUID)),
			0, 0, dicdGenerateID,
			uintptr(unsafe.Pointer(&dev)),
		)
		if ok == 0 {
			return fmt.Errorf("SetupDiCreateDeviceInfoW: %w", callErr)
		}
		hwMultiSZ := append(windows.StringToUTF16(HardwareID), 0)
		const spdrpHardwareID = 1
		ok, _, callErr = pSetupDiSetDeviceRegistryPropertyW.Call(
			devInfo,
			uintptr(unsafe.Pointer(&dev)),
			spdrpHardwareID,
			uintptr(unsafe.Pointer(&hwMultiSZ[0])),
			uintptr(len(hwMultiSZ)*2),
		)
		if ok == 0 {
			return fmt.Errorf("SetupDiSetDeviceRegistryPropertyW: %w", callErr)
		}
		const difRegisterDevice = 0x19
		ok, _, callErr = pSetupDiCallClassInstaller.Call(difRegisterDevice, devInfo, uintptr(unsafe.Pointer(&dev)))
		if ok == 0 {
			return fmt.Errorf("SetupDiCallClassInstaller: %w", callErr)
		}
	}

	const installFlagForce = 0x1
	var reboot int32
	ok, _, callErr := pUpdateDriverForPlugAndPlayDevicesW.Call(
		0,
		uintptr(unsafe.Pointer(hwIDPtr)),
		uintptr(unsafe.Pointer(infPtr)),
		installFlagForce,
		uintptr(unsafe.Pointer(&reboot)),
	)
	if ok == 0 {
		return fmt.Errorf("UpdateDriverForPlugAndPlayDevicesW: %w", callErr)
	}
	return nil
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

func runElevatedSelf(exe, params string) error {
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
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	args, err := windows.UTF16PtrFromString(params)
	if err != nil {
		return err
	}
	info := shellExecuteInfo{
		size:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		mask:       keepProcess | synchronous,
		verb:       verb,
		file:       file,
		parameters: args,
		show:       windows.SW_HIDE,
	}
	exec := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	ok, _, err := exec.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return err
	}
	if info.process == 0 {
		return errors.New("missing Windows installer process")
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("virtual display installer exited with code %d", code)
	}
	return nil
}
