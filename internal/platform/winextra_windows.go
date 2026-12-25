//go:build windows

package platform

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"anyremote/internal/protocol"
)

const winAllDisplaysID = protocol.DisplayStreamFlag | 99

var (
	shell32 = windows.NewLazySystemDLL("shell32.dll")

	pEnumDisplayMonitors       = user32.NewProc("EnumDisplayMonitors")
	pGetMonitorInfoW           = user32.NewProc("GetMonitorInfoW")
	pGetCursorInfo             = user32.NewProc("GetCursorInfo")
	pGetIconInfo               = user32.NewProc("GetIconInfo")
	pDrawIconEx                = user32.NewProc("DrawIconEx")
	pDestroyIcon               = user32.NewProc("DestroyIcon")
	pOpenInputDesktop          = user32.NewProc("OpenInputDesktop")
	pCloseDesktop              = user32.NewProc("CloseDesktop")
	pGetUserObjectInformationW = user32.NewProc("GetUserObjectInformationW")
	pSHGetFileInfoW            = shell32.NewProc("SHGetFileInfoW")
)

type winMonitorInfoEx struct {
	CbSize     uint32
	Monitor    winRect
	Work       winRect
	Flags      uint32
	DeviceName [32]uint16
}

type winMonitor struct {
	rect    winRect
	primary bool
	devName string
}

// Go keeps every callback it makes for Windows for good and ends the process at the 2000th, so there
// is one for windows and one for monitors, made once. They only note the handles, which are looked at
// after: asking a window of this process for its title while handles.mu is held could wait forever.
var (
	handles struct {
		mu   sync.Mutex
		list []uintptr
	}
	noteWindow = sync.OnceValue(func() uintptr {
		return windows.NewCallback(func(hwnd, _ uintptr) uintptr {
			handles.list = append(handles.list, hwnd)
			return 1
		})
	})
	noteMonitor = sync.OnceValue(func() uintptr {
		return windows.NewCallback(func(hMon, _, _, _ uintptr) uintptr {
			handles.list = append(handles.list, hMon)
			return 1
		})
	})
)

// noted is the handles enum hands to its callback.
func noted(enum func()) []uintptr {
	handles.mu.Lock()
	defer handles.mu.Unlock()
	handles.list = nil
	enum()
	return handles.list
}

func topWindows() []uintptr {
	return noted(func() { pEnumWindows.Call(noteWindow(), 0) })
}

func rawMonitors() []winMonitor {
	var list []winMonitor
	for _, hMon := range noted(func() { pEnumDisplayMonitors.Call(0, 0, noteMonitor(), 0) }) {
		var mi winMonitorInfoEx
		mi.CbSize = uint32(unsafe.Sizeof(mi))
		if ok, _, _ := pGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			w := mi.Monitor.Right - mi.Monitor.Left
			h := mi.Monitor.Bottom - mi.Monitor.Top
			if w > 0 && h > 0 {
				list = append(list, winMonitor{
					rect:    mi.Monitor,
					primary: mi.Flags&1 != 0, // MONITORINFOF_PRIMARY
					devName: strings.TrimPrefix(windows.UTF16ToString(mi.DeviceName[:]), `\\.\`),
				})
			}
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].primary != list[j].primary {
			return list[i].primary
		}
		if list[i].rect.Left != list[j].rect.Left {
			return list[i].rect.Left < list[j].rect.Left
		}
		return list[i].rect.Top < list[j].rect.Top
	})
	return list
}

func enumWinDisplays() []protocol.DisplayInfo {
	mons := rawMonitors()
	if len(mons) == 0 {
		x, y, w, h := virtualScreen()
		return []protocol.DisplayInfo{{
			DisplayID: winDisplayID,
			Name:      "整个桌面",
			Main:      true,
			Bounds:    protocol.Rect{X: float64(x), Y: float64(y), Width: float64(w), Height: float64(h)},
		}}
	}
	if len(mons) == 1 {
		r := mons[0].rect
		return []protocol.DisplayInfo{{
			DisplayID: winDisplayID,
			Name:      "主显示器",
			Main:      true,
			Bounds: protocol.Rect{
				X:      float64(r.Left),
				Y:      float64(r.Top),
				Width:  float64(r.Right - r.Left),
				Height: float64(r.Bottom - r.Top),
			},
		}}
	}
	out := make([]protocol.DisplayInfo, 0, len(mons)+1)
	for i, m := range mons {
		name := fmt.Sprintf("显示器 %d", i+1)
		if m.primary {
			name = "主显示器"
		}
		out = append(out, protocol.DisplayInfo{
			DisplayID: protocol.DisplayStreamFlag | uint32(i+1),
			Name:      name,
			Main:      m.primary,
			Bounds: protocol.Rect{
				X:      float64(m.rect.Left),
				Y:      float64(m.rect.Top),
				Width:  float64(m.rect.Right - m.rect.Left),
				Height: float64(m.rect.Bottom - m.rect.Top),
			},
		})
	}
	vx, vy, vw, vh := virtualScreen()
	if vw > 0 && vh > 0 {
		out = append(out, protocol.DisplayInfo{
			DisplayID: winAllDisplaysID,
			Name:      "所有显示器",
			Main:      false,
			Bounds:    protocol.Rect{X: float64(vx), Y: float64(vy), Width: float64(vw), Height: float64(vh)},
		})
	}
	return out
}

func displayRect(id uint32) (x, y, w, h int, ok bool) {
	if id == winAllDisplaysID {
		x, y, w, h = virtualScreen()
		return x, y, w, h, w > 0 && h > 0
	}
	mons := rawMonitors()
	if len(mons) == 0 {
		return 0, 0, 0, 0, false
	}
	idx := 0
	if id != 0 {
		raw := int(id &^ protocol.DisplayStreamFlag)
		if raw >= 1 && raw <= len(mons) {
			idx = raw - 1
		}
	}
	r := mons[idx].rect
	return int(r.Left), int(r.Top), int(r.Right - r.Left), int(r.Bottom - r.Top), true
}

func drawWinCursor(memDC uintptr, originX, originY int) {
	type cursorInfo struct {
		CbSize    uint32
		Flags     uint32
		HCursor   uintptr
		ScreenPos struct{ X, Y int32 }
	}
	type iconInfo struct {
		FIcon    int32
		XHotspot uint32
		YHotspot uint32
		HbmMask  uintptr
		HbmColor uintptr
	}
	var ci cursorInfo
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	if ok, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); ok == 0 || ci.Flags&1 == 0 || ci.HCursor == 0 {
		return
	}
	hx, hy := int(ci.ScreenPos.X)-originX, int(ci.ScreenPos.Y)-originY
	var ii iconInfo
	if ok, _, _ := pGetIconInfo.Call(ci.HCursor, uintptr(unsafe.Pointer(&ii))); ok != 0 {
		hx -= int(ii.XHotspot)
		hy -= int(ii.YHotspot)
		if ii.HbmMask != 0 {
			pDeleteObject.Call(ii.HbmMask)
		}
		if ii.HbmColor != 0 {
			pDeleteObject.Call(ii.HbmColor)
		}
	}
	const diNormal = 0x0003
	pDrawIconEx.Call(memDC, uintptr(hx), uintptr(hy), ci.HCursor, 0, 0, 0, 0, diNormal)
}

func winLockStatus() ScreenLockStatus {
	user := os.Getenv("USERNAME")
	const desktopSwitchDesktop = 0x0100
	hDesk, _, _ := pOpenInputDesktop.Call(0, 0, desktopSwitchDesktop)
	if hDesk == 0 {
		// When the workstation is locked or on Winlogon secure desktop, OpenInputDesktop fails in user session.
		return ScreenLockStatus{ScreenLocked: true, LoginUser: user}
	}
	defer pCloseDesktop.Call(hDesk)
	const uoiName = 2
	var buf [128]uint16
	var needed uint32
	if ok, _, _ := pGetUserObjectInformationW.Call(hDesk, uoiName, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2), uintptr(unsafe.Pointer(&needed))); ok != 0 {
		name := windows.UTF16ToString(buf[:])
		if strings.EqualFold(name, "Winlogon") {
			return ScreenLockStatus{ScreenLocked: true, LoginUser: user}
		}
	}
	return ScreenLockStatus{ScreenLocked: false, LoginUser: user}
}

// AppIcon extracts the executable's shell icon as a PNG image of size×size pixels.
func (p *winProvider) AppIcon(appPath string, size int) ([]byte, error) {
	if appPath == "" {
		return nil, errors.New("empty appPath")
	}
	if size <= 0 {
		size = 64
	}
	type shFileInfoW struct {
		HIcon         uintptr
		IIcon         int32
		DwAttributes  uint32
		SzDisplayName [260]uint16
		SzTypeName    [80]uint16
	}
	pathPtr, err := windows.UTF16PtrFromString(appPath)
	if err != nil {
		return nil, err
	}
	var shfi shFileInfoW
	const shgfiIcon, shgfiLargeIcon = 0x000000100, 0x000000000
	if r, _, _ := pSHGetFileInfoW.Call(uintptr(unsafe.Pointer(pathPtr)), 0, uintptr(unsafe.Pointer(&shfi)), uintptr(unsafe.Sizeof(shfi)), shgfiIcon|shgfiLargeIcon); r == 0 || shfi.HIcon == 0 {
		return nil, errors.New("SHGetFileInfoW returned no icon")
	}
	defer pDestroyIcon.Call(shfi.HIcon)

	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("GetDC failed")
	}
	defer pReleaseDC.Call(0, screen)
	mem, _, _ := pCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil, errors.New("CreateCompatibleDC failed")
	}
	defer pDeleteDC.Call(mem)

	type bitmapInfoHeader struct {
		Size                         uint32
		Width, Height                int32
		Planes, BitCount             uint16
		Compression, SizeImage       uint32
		XPels, YPels, ClrUsed, ClrIm uint32
	}
	bi := bitmapInfoHeader{Width: int32(size), Height: -int32(size), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	bmp, _, _ := pCreateDIBSection.Call(mem, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return nil, errors.New("CreateDIBSection failed")
	}
	defer pDeleteObject.Call(bmp)
	old, _, _ := pSelectObject.Call(mem, bmp)
	defer pSelectObject.Call(mem, old)

	const diNormal = 0x0003
	if ok, _, _ := pDrawIconEx.Call(mem, 0, 0, shfi.HIcon, uintptr(size), uintptr(size), 0, 0, diNormal); ok == 0 {
		return nil, errors.New("DrawIconEx failed")
	}
	pix := make([]byte, size*size*4)
	copy(pix, unsafe.Slice((*byte)(bits), len(pix)))
	return bgraIconToPNG(pix, size)
}

// WriteClipboardFiles places local file paths onto the Windows clipboard as CF_HDROP so Explorer and apps can paste them.
func (p *winProvider) WriteClipboardFiles(paths []string) error {
	clean := make([]string, 0, len(paths))
	for _, path := range paths {
		if path == "" {
			continue
		}
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		clean = append(clean, path)
	}
	raw := encodeWinDropFiles(clean)
	if len(raw) == 0 {
		return errors.New("no file paths for clipboard")
	}
	if !openClipboard() {
		return errors.New("剪贴板被别的程序占着")
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	const gmemMoveable = 0x2
	const cfHDrop = 15
	h, _, _ := pGlobalAlloc.Call(gmemMoveable, uintptr(len(raw)))
	if h == 0 {
		return errors.New("GlobalAlloc 失败")
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		return errors.New("GlobalLock 失败")
	}
	copy(unsafe.Slice((*byte)(ptrOf(ptr)), len(raw)), raw)
	pGlobalUnlock.Call(h)
	if r, _, e := pSetClipboardData.Call(cfHDrop, h); r == 0 {
		return fmt.Errorf("写不进文件剪贴板：%v", e)
	}
	s, _, _ := pGetClipboardSequenceNumber.Call()
	p.clipMu.Lock()
	p.ownSeq = uint32(s)
	p.clipMu.Unlock()
	return nil
}
