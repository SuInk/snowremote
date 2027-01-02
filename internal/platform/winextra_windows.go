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
	pEnumDisplaySettingsW      = user32.NewProc("EnumDisplaySettingsW")
	pGetMonitorInfoW           = user32.NewProc("GetMonitorInfoW")
	pGetCursorInfo             = user32.NewProc("GetCursorInfo")
	pLoadCursorW               = user32.NewProc("LoadCursorW")
	pGetIconInfo               = user32.NewProc("GetIconInfo")
	pDrawIconEx                = user32.NewProc("DrawIconEx")
	pDestroyIcon               = user32.NewProc("DestroyIcon")
	pOpenInputDesktop          = user32.NewProc("OpenInputDesktop")
	pCloseDesktop              = user32.NewProc("CloseDesktop")
	pGetUserObjectInformationW = user32.NewProc("GetUserObjectInformationW")
	pGetObjectW                = gdi32.NewProc("GetObjectW")
	pGdiFlush                  = gdi32.NewProc("GdiFlush")
	pSystemParametersInfoW     = user32.NewProc("SystemParametersInfoW")
	pGetSysColor               = user32.NewProc("GetSysColor")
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
	work    winRect // without the taskbar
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
					work:    mi.Work,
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

// winDevMode is DEVMODEW, in 32-bit words.
type winDevMode [55]uint32

// displayMode is a display's mode n, or its current one for -1.
func displayMode(devName string, n int) (w, h, hz int, ok bool) {
	name, err := windows.UTF16PtrFromString(`\\.\` + devName)
	if err != nil {
		return 0, 0, 0, false
	}
	var m winDevMode
	m[17] = uint32(unsafe.Sizeof(m)) // dmSize
	r, _, _ := pEnumDisplaySettingsW.Call(uintptr(unsafe.Pointer(name)), uintptr(uint32(int32(n))), uintptr(unsafe.Pointer(&m)))
	return int(m[43]), int(m[44]), int(m[46]), r != 0
}

// refreshRate is how often the display that shows most of a stream refreshes; 60 when Windows
// doesn't say.
func refreshRate(id uint32) int {
	x, y, w, h, err := targetRect(id)
	if err != nil {
		return 60
	}
	best, hz := 0, 60
	for _, m := range rawMonitors() {
		part := max(0, min(x+w, int(m.rect.Right))-max(x, int(m.rect.Left))) *
			max(0, min(y+h, int(m.rect.Bottom))-max(y, int(m.rect.Top)))
		if part <= best {
			continue
		}
		best = part
		if _, _, now, ok := displayMode(m.devName, -1); ok && now > 1 { // 0 and 1: the screen's own default
			hz = now
		} else {
			hz = 60
		}
	}
	return hz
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

type winCursorInfo struct {
	CbSize    uint32
	Flags     uint32
	HCursor   uintptr
	ScreenPos struct{ X, Y int32 }
}

type winIconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  uintptr
	HbmColor uintptr
}

// PointerShape is what the mouse pointer looks like.
func (p *winProvider) PointerShape() (protocol.PointerShape, bool) {
	if currentSession().attachment == winConsoleLogin {
		return protocol.PointerShape{}, false
	}
	var ci winCursorInfo
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	if ok, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); ok == 0 {
		return protocol.PointerShape{}, false
	}
	if ci.Flags&1 == 0 || ci.HCursor == 0 {
		return protocol.PointerShape{Hidden: true}, true
	}
	return p.pointer.ofCursor(ci.HCursor)
}

// wakePointer brings back the pointer Windows puts away until a mouse moves: after a start, a touch
// or a pen. Neither SetCursorPos nor a move by nothing counts, so it goes a pixel over and back; at
// the edge of the screen one of the two still moves it.
func wakePointer() {
	const suppressed = 0x2 // CURSOR_SUPPRESSED
	var ci winCursorInfo
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	if ok, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); ok == 0 || ci.Flags&suppressed == 0 {
		return
	}
	for _, dx := range []int32{1, -1} {
		in := mouseINPUT{Mi: mouseInput{Dx: dx, Flags: 0x1}} // MOVE
		adminInput.playInput(unsafe.Pointer(&in), 1, unsafe.Sizeof(in))
	}
}

// ofCursor is what a cursor (HCURSOR) looks like.
func (c *pointerCache) ofCursor(cursor uintptr) (protocol.PointerShape, bool) {
	none := protocol.PointerShape{}
	w, h, hotX, hotY, ok := cursorSize(cursor)
	if !ok {
		return none, false
	}
	black, white, err := drawPointerTwice(cursor, w, h)
	if err != nil {
		return none, false
	}
	// A pointer is 32 pixels at 100 %, and more on a scaled screen.
	const smCxCursor = 13
	scale := 1.0
	if cx, _, _ := pGetSystemMetrics.Call(smCxCursor); int32(cx) > 32 {
		scale = float64(int32(cx)) / 32
	}
	return c.shape(pointerFromTwo(black, white, w, h), hotX, hotY, scale)
}

// cursorSize is a cursor's size and hot spot in pixels.
func cursorSize(cursor uintptr) (w, h, hotX, hotY int, ok bool) {
	var ii winIconInfo
	if ok, _, _ := pGetIconInfo.Call(cursor, uintptr(unsafe.Pointer(&ii))); ok == 0 {
		return 0, 0, 0, 0, false
	}
	// Its size is its bitmap's; one without colors keeps two masks in one bitmap, one above the other.
	type bitmap struct {
		Type, Width, Height, WidthBytes int32
		Planes, BitsPixel               uint16
		Bits                            uintptr
	}
	var bm bitmap
	from := ii.HbmColor
	if from == 0 {
		from = ii.HbmMask
	}
	got, _, _ := pGetObjectW.Call(from, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	w, h = int(bm.Width), int(bm.Height)
	if ii.HbmColor == 0 {
		h /= 2
	}
	for _, b := range []uintptr{ii.HbmMask, ii.HbmColor} {
		if b != 0 {
			pDeleteObject.Call(b)
		}
	}
	return w, h, int(ii.XHotspot), int(ii.YHotspot), got != 0 && w > 0 && h > 0 && w <= 512 && h <= 512
}

// drawPointerTwice draws a pointer on black and on white (BGRA): what shows through, and what
// inverts the screen, comes out of the difference (pointerFromTwo).
func drawPointerTwice(cursor uintptr, w, h int) (black, white []byte, err error) {
	screen, _, _ := pGetDC.Call(0)
	if screen == 0 {
		return nil, nil, errors.New("GetDC failed")
	}
	defer pReleaseDC.Call(0, screen)
	mem, _, _ := pCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil, nil, errors.New("CreateCompatibleDC failed")
	}
	defer pDeleteDC.Call(mem)
	type bitmapInfoHeader struct {
		Size                         uint32
		Width, Height                int32
		Planes, BitCount             uint16
		Compression, SizeImage       uint32
		XPels, YPels, ClrUsed, ClrIm uint32
	}
	bi := bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	bmp, _, _ := pCreateDIBSection.Call(mem, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		return nil, nil, errors.New("CreateDIBSection failed")
	}
	defer pDeleteObject.Call(bmp)
	old, _, _ := pSelectObject.Call(mem, bmp)
	defer pSelectObject.Call(mem, old)
	pix := unsafe.Slice((*byte)(bits), w*h*4)
	draw := func(back byte) ([]byte, error) {
		for i := range pix {
			pix[i] = back
		}
		const diNormal = 0x0003
		if ok, _, _ := pDrawIconEx.Call(mem, 0, 0, cursor, uintptr(w), uintptr(h), 0, 0, diNormal); ok == 0 {
			return nil, errors.New("DrawIconEx failed")
		}
		pGdiFlush.Call()
		return append([]byte(nil), pix...), nil
	}
	if black, err = draw(0); err != nil {
		return nil, nil, err
	}
	white, err = draw(255)
	return black, white, err
}

// wallpaper is the main screen's desktop picture, with no windows on it. One color with no picture is
// that color.
func (p *winProvider) wallpaper(maxWidth int) ([]byte, int, int, error) {
	_, _, sw, sh, ok := displayRect(0)
	if !ok {
		return nil, 0, 0, errNoWallpaper
	}
	const spiGetDeskWallpaper, colorDesktop = 0x73, 1
	var buf [1024]uint16
	if ok, _, _ := pSystemParametersInfoW.Call(spiGetDeskWallpaper, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])), 0); ok == 0 {
		return nil, 0, 0, errNoWallpaper
	}
	name := windows.UTF16ToString(buf[:])
	if name == "" {
		c, _, _ := pGetSysColor.Call(colorDesktop) // 0x00BBGGRR
		return fillScreen(oneColor(byte(c), byte(c>>8), byte(c>>16)), sw, sh, maxWidth)
	}
	// Windows' own copy, a JPEG, for a picture of a kind not read here (HEIC, WebP).
	own := filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Themes\TranscodedWallpaper`)
	return p.wall.of([]string{name, own}, sw, sh, maxWidth)
}

func drawWinCursor(memDC uintptr, originX, originY int) {
	var ci winCursorInfo
	ci.CbSize = uint32(unsafe.Sizeof(ci))
	if ok, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); ok == 0 || ci.Flags&1 == 0 || ci.HCursor == 0 {
		return
	}
	hx, hy := int(ci.ScreenPos.X)-originX, int(ci.ScreenPos.Y)-originY
	var ii winIconInfo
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

// winLockStatus counts the secure desktop as locked, unless it can be shown and used like the rest.
func winLockStatus() ScreenLockStatus {
	session := currentSession()
	status := ScreenLockStatus{LoginUser: os.Getenv("USERNAME"), SessionGeneration: session.generation}
	if session.attachment == winDisconnected {
		// Older viewers already pause and restart on a lock transition.
		status.SessionDisconnected, status.ScreenLocked = true, true
		return status
	}
	if session.attachment == winConsoleLogin {
		// Like a local lock screen that the helper can already display.
		status.Secure = true
		return status
	}
	status.Secure = secureDesktop()
	status.ScreenLocked = status.Secure && !adminPicture.up()
	return status
}

// AppIcon extracts the executable's shell icon as a PNG image of size×size pixels.
func (p *winProvider) AppIcon(appPath string, size int) ([]byte, error) {
	if appPath == "" {
		return nil, errors.New("empty appPath")
	}
	if size <= 0 {
		size = 64
	}
	if strings.HasPrefix(appPath, winAppsFolder) {
		return startAppIcon(appPath, size)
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
// For a single image file, it also writes CF_DIB and "PNG" (matching macOS) so chat/Electron/browser apps can paste the image.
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
	var imgPNG, imgDIB []byte
	if len(clean) == 1 {
		imgPNG, imgDIB, _ = imageFileToClipboardPNGAndDIB(clean[0])
	}
	if !openClipboard() {
		return errors.New("剪贴板被别的程序占着")
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	const (
		cfDIB   = 8
		cfHDrop = 15
	)
	if err := setClipboardGlobalBytes(cfHDrop, raw); err != nil {
		return fmt.Errorf("写不进文件剪贴板：%v", err)
	}
	if len(imgDIB) > 0 {
		_ = setClipboardGlobalBytes(cfDIB, imgDIB)
	}
	if len(imgPNG) > 0 {
		if pngFmt := winPNGClipboardFormat(); pngFmt != 0 {
			_ = setClipboardGlobalBytes(pngFmt, imgPNG)
		}
	}
	s, _, _ := pGetClipboardSequenceNumber.Call()
	p.clipMu.Lock()
	p.ownSeq = uint32(s)
	p.clipMu.Unlock()
	return nil
}
