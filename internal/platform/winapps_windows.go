package platform

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The computer's apps, for the phone to open: what the Start menu lists under all apps.

var (
	pSHCreateItemFromParsingName = windows.NewLazySystemDLL("shell32.dll").NewProc("SHCreateItemFromParsingName")
	pCoTaskMemFree               = ole32DLL.NewProc("CoTaskMemFree")
	pCoUninitialize              = ole32DLL.NewProc("CoUninitialize")
	pGetDIBits                   = gdi32.NewProc("GetDIBits")
	pSHGetPropertyStoreForWindow = windows.NewLazySystemDLL("shell32.dll").NewProc("SHGetPropertyStoreForWindow")
	pGetApplicationUserModelId   = kernel32.NewProc("GetApplicationUserModelId")

	iidShellItem         = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
	iidShellItem2        = windows.GUID{Data1: 0x7e9fb0d3, Data2: 0x919f, Data3: 0x4307, Data4: [8]byte{0xab, 0x2e, 0x9b, 0x18, 0x60, 0x31, 0x0c, 0x93}}
	iidEnumShellItems    = windows.GUID{Data1: 0x70629033, Data2: 0xe363, Data3: 0x4a28, Data4: [8]byte{0xa5, 0x67, 0x0d, 0xb7, 0x80, 0x06, 0xe6, 0xd7}}
	iidShellImageFactory = windows.GUID{Data1: 0xbcc18b79, Data2: 0xba16, Data3: 0x442f, Data4: [8]byte{0x80, 0xc4, 0x8a, 0x59, 0xc3, 0x0c, 0x46, 0x3b}}
	bhidEnumItems        = windows.GUID{Data1: 0x94f60519, Data2: 0x2850, Data3: 0x4924, Data4: [8]byte{0xaa, 0x5a, 0xd1, 0x5e, 0x84, 0x86, 0x80, 0x39}}

	pkeyLinkTarget   = propertyKey{windows.GUID{Data1: 0xb9b4b3fc, Data2: 0x2b51, Data3: 0x4a42, Data4: [8]byte{0xb5, 0xd8, 0x32, 0x41, 0x46, 0xaf, 0xcf, 0x25}}, 2}
	iidPropertyStore = windows.GUID{Data1: 0x886d8eeb, Data2: 0x8cf2, Data3: 0x4446, Data4: [8]byte{0x8d, 0x02, 0xcd, 0xba, 0x1d, 0xbd, 0xcf, 0x99}}
	pkeyAppID        = propertyKey{windows.GUID{Data1: 0x9f4c2855, Data2: 0x9f79, Data3: 0x4b39, Data4: [8]byte{0xa8, 0xd0, 0xe1, 0xd4, 0x2d, 0xe1, 0xd5, 0xf3}}, 5}
	pkeyLinkArgs     = propertyKey{windows.GUID{Data1: 0x436f2667, Data2: 0x14e2, Data3: 0x4feb, Data4: [8]byte{0xb3, 0x0a, 0x14, 0x6c, 0x53, 0xb5, 0xb6, 0x74}}, 100}
)

type propertyKey struct {
	set windows.GUID
	id  uint32
}

// inShell runs f on a thread of its own where the shell's objects can be used.
func inShell(f func() error) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // and never unlocked: the thread ends with this
		const apartment, noOLE1 = 2, 4
		if hr, _, _ := pCoInitializeEx.Call(0, apartment|noOLE1); comFailed(hr) {
			done <- hrErr("CoInitializeEx", hr)
			return
		}
		defer pCoUninitialize.Call()
		done <- f()
	}()
	return <-done
}

func shellItem(name string, iid *windows.GUID) (uintptr, error) {
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	var p uintptr
	if hr, _, _ := pSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(n)), 0, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&p))); comFailed(hr) || p == 0 {
		return 0, hrErr("SHCreateItemFromParsingName", hr)
	}
	return p, nil
}

// ownString is a string a shell object gave, which is freed.
func ownString(hr, p uintptr) string {
	if p == 0 {
		return ""
	}
	defer pCoTaskMemFree.Call(p)
	if comFailed(hr) {
		return ""
	}
	return windows.UTF16PtrToString((*uint16)(nativePtr(p)))
}

// InstalledApps: see AppLister.
func (p *winProvider) InstalledApps() ([]InstalledApp, error) {
	var out []InstalledApp
	err := inShell(func() error {
		folder, err := shellItem(strings.TrimSuffix(winAppsFolder, `\`), &iidShellItem)
		if err != nil {
			return err
		}
		defer comFree(&folder)
		const bindToHandler, getDisplayName, getString, next = 3, 5, 17, 3
		var items uintptr
		if hr := comCall(folder, bindToHandler, 0, uintptr(unsafe.Pointer(&bhidEnumItems)), uintptr(unsafe.Pointer(&iidEnumShellItems)), uintptr(unsafe.Pointer(&items))); comFailed(hr) || items == 0 {
			return hrErr("AppsFolder", hr)
		}
		defer comFree(&items)
		for {
			var it uintptr
			if hr := comCall(items, next, 1, uintptr(unsafe.Pointer(&it)), 0); hr != 0 || it == 0 {
				return nil
			}
			shown := func(as uint32) string {
				var s uintptr
				hr := comCall(it, getDisplayName, uintptr(as), uintptr(unsafe.Pointer(&s)))
				return ownString(hr, s)
			}
			const normalDisplay, parentRelativeParsing = 0, 0x80018001
			name, id := shown(normalDisplay), shown(parentRelativeParsing)
			var target, args string
			var it2 uintptr
			if hr := comCall(it, comQueryInterface, uintptr(unsafe.Pointer(&iidShellItem2)), uintptr(unsafe.Pointer(&it2))); !comFailed(hr) && it2 != 0 {
				prop := func(k *propertyKey) string {
					var s uintptr
					hr := comCall(it2, getString, uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(&s)))
					return ownString(hr, s)
				}
				target, args = prop(&pkeyLinkTarget), prop(&pkeyLinkArgs)
				comFree(&it2)
			}
			comFree(&it)
			if a, ok := winStartApp(name, id, target, args); ok {
				out = append(out, a)
			}
		}
	})
	return out, err
}

// OpenApp: see AppOpener.
func (p *winProvider) OpenApp(a InstalledApp) error {
	if !strings.HasPrefix(a.Path, winAppsFolder) {
		return errors.New("打不开这个应用")
	}
	return inShell(func() error {
		verb, _ := windows.UTF16PtrFromString("open")
		file, err := windows.UTF16PtrFromString(a.Path)
		if err != nil {
			return err
		}
		if err := windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL); err != nil {
			return fmt.Errorf("打不开 %s：%w", a.Name, err)
		}
		return nil
	})
}

// storeApps are the application IDs of windows seen, by window: "" for one that isn't of a Store app.
var storeApps struct {
	mu  sync.Mutex
	ids map[uintptr]storeApp
}

type storeApp struct {
	pid uint32
	id  string
}

// storeAppID is the application ID of the Store app a window is of, "" for others. frame: the window
// belongs to the program that frames such apps' windows, rather than to the app.
func storeAppID(h uintptr, pid uint32, frame bool) string {
	storeApps.mu.Lock()
	defer storeApps.mu.Unlock()
	if a, ok := storeApps.ids[h]; ok && a.pid == pid {
		return a.id
	}
	var id string
	if frame {
		_ = inShell(func() error { id = windowAppID(h); return nil })
		if id == "" {
			return "" // perhaps not told yet
		}
	} else {
		id = processAppID(pid)
	}
	if storeApps.ids == nil || len(storeApps.ids) > 1000 {
		storeApps.ids = map[uintptr]storeApp{}
	}
	storeApps.ids[h] = storeApp{pid, id}
	return id
}

func processAppID(pid uint32) string {
	if pGetApplicationUserModelId.Find() != nil {
		return ""
	}
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(p)
	var buf [256]uint16
	n := uint32(len(buf))
	if r, _, _ := pGetApplicationUserModelId.Call(uintptr(p), uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&buf[0]))); r != 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:])
}

func windowAppID(h uintptr) string {
	var store uintptr
	if hr, _, _ := pSHGetPropertyStoreForWindow.Call(h, uintptr(unsafe.Pointer(&iidPropertyStore)), uintptr(unsafe.Pointer(&store))); comFailed(hr) || store == 0 {
		return ""
	}
	defer comFree(&store)
	const getValue, lpwstr = 5, 31
	var v struct { // PROPVARIANT
		kind uint16
		_    [3]uint16
		p    uintptr
		_    uintptr
	}
	if hr := comCall(store, getValue, uintptr(unsafe.Pointer(&pkeyAppID)), uintptr(unsafe.Pointer(&v))); comFailed(hr) || v.kind != lpwstr {
		return ""
	}
	return ownString(0, v.p)
}

// startAppIcon is the icon of an app of InstalledApps, size×size.
func startAppIcon(path string, size int) (png []byte, err error) {
	err = inShell(func() error {
		f, err := shellItem(path, &iidShellImageFactory)
		if err != nil {
			return err
		}
		defer comFree(&f)
		const getImage, iconOnly = 3, 4
		var bmp uintptr
		// SIZE goes by value: both halves in one register.
		if hr := comCall(f, getImage, uintptr(uint64(size)|uint64(size)<<32), iconOnly, uintptr(unsafe.Pointer(&bmp))); comFailed(hr) || bmp == 0 {
			return hrErr("GetImage", hr)
		}
		defer pDeleteObject.Call(bmp)
		dc, _, _ := pGetDC.Call(0)
		if dc == 0 {
			return errors.New("GetDC failed")
		}
		defer pReleaseDC.Call(0, dc)
		bi := struct {
			Size                         uint32
			Width, Height                int32
			Planes, BitCount             uint16
			Compression, SizeImage       uint32
			XPels, YPels, ClrUsed, ClrIm uint32
			_                            [4]uint32
		}{Size: 40, Width: int32(size), Height: -int32(size), Planes: 1, BitCount: 32}
		pix := make([]byte, size*size*4)
		if n, _, _ := pGetDIBits.Call(dc, bmp, 0, uintptr(size), uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&bi)), 0); int(n) < size {
			return errors.New("GetDIBits failed")
		}
		png, err = bgraIconToPNG(pix, size)
		return err
	})
	return png, err
}
