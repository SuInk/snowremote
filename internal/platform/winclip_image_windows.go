//go:build windows

package platform

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pRegisterClipboardFormatW = user32.NewProc("RegisterClipboardFormatW")
	pGlobalSize               = kernel32.NewProc("GlobalSize")

	winPNGFormatOnce sync.Once
	winPNGFormatID   uintptr
)

func winPNGClipboardFormat() uintptr {
	winPNGFormatOnce.Do(func() {
		name, _ := windows.UTF16PtrFromString("PNG")
		r, _, _ := pRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(name)))
		winPNGFormatID = r
	})
	return winPNGFormatID
}

// ReadClipboardImage reports a PNG image from the Windows clipboard when it changed since lastChange,
// not when the change was this host's own.
func (p *winProvider) ReadClipboardImage(lastChange int64) ([]byte, int64, bool) {
	s, _, _ := pGetClipboardSequenceNumber.Call()
	cur := int64(uint32(s))
	if cur == lastChange {
		return nil, cur, false
	}
	p.clipMu.Lock()
	own := uint32(s) == p.ownSeq
	p.clipMu.Unlock()
	if own || !openClipboard() {
		return nil, cur, false
	}
	defer pCloseClipboard.Call()

	// 1. Prefer native "PNG" clipboard format when present (browsers, Snipping Tool, Electron, etc.).
	if pngFmt := winPNGClipboardFormat(); pngFmt != 0 {
		if raw := readClipboardGlobalBytes(pngFmt); len(raw) > 0 {
			return raw, cur, true
		}
	}

	// 2. Fallback to standard CF_DIB (format 8) and encode to PNG.
	const cfDIB = 8
	if dib := readClipboardGlobalBytes(cfDIB); len(dib) > 0 {
		if pngData, err := dibToPNG(dib); err == nil && len(pngData) > 0 {
			return pngData, cur, true
		}
	}
	return nil, cur, false
}

func readClipboardGlobalBytes(format uintptr) []byte {
	h, _, _ := pGetClipboardData.Call(format)
	if h == 0 {
		return nil
	}
	sz, _, _ := pGlobalSize.Call(h)
	if sz == 0 || sz > 64<<20 {
		return nil
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		return nil
	}
	defer pGlobalUnlock.Call(h)
	out := make([]byte, sz)
	copy(out, unsafe.Slice((*byte)(ptrOf(ptr)), sz))
	return out
}

// WriteClipboardImage places a PNG image onto the Windows clipboard as both "PNG" and CF_DIB
// so both modern and legacy Windows apps can paste it.
func (p *winProvider) WriteClipboardImage(pngData []byte) error {
	if len(pngData) == 0 {
		return errors.New("empty clipboard image")
	}
	dib, err := pngToDIB(pngData)
	if err != nil {
		return err
	}
	if !openClipboard() {
		return errors.New("剪贴板被别的程序占着")
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()

	const cfDIB = 8
	if err := setClipboardGlobalBytes(cfDIB, dib); err != nil {
		return fmt.Errorf("写不进图片剪贴板：%v", err)
	}
	if pngFmt := winPNGClipboardFormat(); pngFmt != 0 {
		_ = setClipboardGlobalBytes(pngFmt, pngData)
	}
	s, _, _ := pGetClipboardSequenceNumber.Call()
	p.clipMu.Lock()
	p.ownSeq = uint32(s)
	p.clipMu.Unlock()
	return nil
}

func setClipboardGlobalBytes(format uintptr, data []byte) error {
	const gmemMoveable = 0x2
	h, _, _ := pGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if h == 0 {
		return errors.New("GlobalAlloc 失败")
	}
	ptr, _, _ := pGlobalLock.Call(h)
	if ptr == 0 {
		return errors.New("GlobalLock 失败")
	}
	copy(unsafe.Slice((*byte)(ptrOf(ptr)), len(data)), data)
	pGlobalUnlock.Call(h)
	if r, _, e := pSetClipboardData.Call(format, h); r == 0 {
		return e
	}
	return nil
}
