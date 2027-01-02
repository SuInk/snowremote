package platform

// Platform-independent parts of the Windows host (provider_windows.go): key names to virtual-key
// codes and the modifiers to hold. They build everywhere so their tests run on any machine.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"unicode/utf16"
)

// Windows virtual-key codes the host presses.
const (
	vkBack    = 0x08
	vkTab     = 0x09
	vkReturn  = 0x0D
	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12 // Alt
	vkEscape  = 0x1B
	vkSpace   = 0x20
	vkPrior   = 0x21
	vkNext    = 0x22
	vkEnd     = 0x23
	vkHome    = 0x24
	vkLeft    = 0x25
	vkUp      = 0x26
	vkRight   = 0x27
	vkDown    = 0x28
	vkDelete  = 0x2E
	vkLWin    = 0x5B
	vkF1      = 0x70
)

type winKey struct {
	vk      uint16
	unicode uint16
	up      bool
}

// A partial GUID list is not a usable count. Let the caller try the next registry key.
func winSpaceCount(ids []byte) int {
	if len(ids)%16 != 0 {
		return 0
	}
	return len(ids) / 16
}

// winCurrentSpace returns the 1-based index of current (16-byte GUID) in ids, or 1 if not found.
func winCurrentSpace(ids, current []byte) int {
	if len(ids)%16 != 0 || len(current) != 16 {
		return 1
	}
	for i := 0; i+16 <= len(ids); i += 16 {
		match := true
		for j := 0; j < 16; j++ {
			if ids[i+j] != current[j] {
				match = false
				break
			}
		}
		if match {
			return i/16 + 1
		}
	}
	return 1
}

// formatWinGUID formats a 16-byte little-endian Windows GUID as "{XXXXXXXX-XXXX-XXXX-XXXX-XXXXXXXXXXXX}".
func formatWinGUID(b []byte) string {
	if len(b) != 16 {
		return ""
	}
	return fmt.Sprintf("{%02X%02X%02X%02X-%02X%02X-%02X%02X-%02X%02X-%02X%02X%02X%02X%02X%02X}",
		b[3], b[2], b[1], b[0], b[5], b[4], b[7], b[6], b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15])
}

func winSpaceShortcut(way int) []winKey {
	if way == 0 {
		return []winKey{{vk: vkLWin}, {vk: vkTab}, {vk: vkTab, up: true}, {vk: vkLWin, up: true}}
	}
	arrow := uint16(vkLeft)
	if way > 0 {
		arrow = vkRight
	}
	return []winKey{{vk: vkControl}, {vk: vkLWin}, {vk: arrow},
		{vk: arrow, up: true}, {vk: vkLWin, up: true}, {vk: vkControl, up: true}}
}

// winOEMKeys are the US-layout punctuation keys.
var winOEMKeys = map[rune]uint16{
	';': 0xBA, '=': 0xBB, ',': 0xBC, '-': 0xBD, '.': 0xBE, '/': 0xBF, '`': 0xC0,
	'[': 0xDB, '\\': 0xDC, ']': 0xDD, '\'': 0xDE,
}

// winVKForName is the virtual key for a key name (as x11KeysymForName takes them, or a Mac key code
// turned into a name with macKeyNames).
func winVKForName(name string) (uint16, bool) {
	n := strings.ToLower(name)
	switch n {
	case "shift":
		return vkShift, true
	case "ctrl", "control", "cmd", "command":
		return vkControl, true
	case "alt", "option", "opt":
		return vkMenu, true
	case "meta", "super", "win":
		return vkLWin, true
	case "return", "enter":
		return vkReturn, true
	case "tab":
		return vkTab, true
	case "space", " ":
		return vkSpace, true
	case "backspace":
		return vkBack, true
	case "delete", "forwarddelete":
		return vkDelete, true
	case "escape", "esc":
		return vkEscape, true
	case "home":
		return vkHome, true
	case "end":
		return vkEnd, true
	case "pageup":
		return vkPrior, true
	case "pagedown":
		return vkNext, true
	case "left", "arrowleft":
		return vkLeft, true
	case "right", "arrowright":
		return vkRight, true
	case "up", "arrowup":
		return vkUp, true
	case "down", "arrowdown":
		return vkDown, true
	case "equal":
		return winOEMKeys['='], true
	case "minus":
		return winOEMKeys['-'], true
	case "bracketleft":
		return winOEMKeys['['], true
	case "bracketright":
		return winOEMKeys[']'], true
	case "quote":
		return winOEMKeys['\''], true
	case "semicolon":
		return winOEMKeys[';'], true
	case "comma":
		return winOEMKeys[','], true
	case "period":
		return winOEMKeys['.'], true
	case "slash":
		return winOEMKeys['/'], true
	case "backslash":
		return winOEMKeys['\\'], true
	case "grave", "backquote":
		return winOEMKeys['`'], true
	}
	if len(n) >= 2 && n[0] == 'f' {
		k := 0
		for _, c := range n[1:] {
			if c < '0' || c > '9' {
				k = -1
				break
			}
			k = k*10 + int(c-'0')
		}
		if k >= 1 && k <= 24 {
			return uint16(vkF1 + k - 1), true
		}
	}
	rs := []rune(n)
	if len(rs) == 1 {
		r := rs[0]
		switch {
		case r >= 'a' && r <= 'z':
			return uint16(r - 'a' + 'A'), true
		case r >= '0' && r <= '9':
			return uint16(r), true
		}
		if vk, ok := winOEMKeys[r]; ok {
			return vk, true
		}
	}
	return 0, false
}

// winModifierVKs are the modifier keys to hold for the clients' modifier names. As on Linux, the
// clients speak the Mac's shortcuts, so "cmd" is Ctrl here; "win"/"super"/"meta" is the Windows key.
func winModifierVKs(mods []string) []uint16 {
	var out []uint16
	add := func(vk uint16) {
		for _, k := range out {
			if k == vk {
				return
			}
		}
		out = append(out, vk)
	}
	for _, m := range mods {
		switch strings.ToLower(m) {
		case "cmd", "command", "ctrl", "control":
			add(vkControl)
		case "super", "meta", "win":
			add(vkLWin)
		case "alt", "option", "opt":
			add(vkMenu)
		case "shift":
			add(vkShift)
		}
	}
	return out
}

// encodeWinDropFiles builds a Win32 CF_HDROP DROPFILES structure (20-byte header + UTF-16 file list + double-NUL).
func encodeWinDropFiles(paths []string) []byte {
	var clean []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p != "" {
			clean = append(clean, p)
		}
	}
	if len(clean) == 0 {
		return nil
	}
	var u16 []uint16
	for _, p := range clean {
		u16 = append(u16, utf16.Encode([]rune(p))...)
		u16 = append(u16, 0)
	}
	u16 = append(u16, 0)

	// DROPFILES: DWORD pFiles (20), POINT pt (8 bytes), BOOL fNC (4 bytes), BOOL fWide (4 bytes = 1).
	buf := make([]byte, 20+len(u16)*2)
	binary.LittleEndian.PutUint32(buf[0:4], 20)
	binary.LittleEndian.PutUint32(buf[16:20], 1) // fWide = TRUE
	for i, v := range u16 {
		binary.LittleEndian.PutUint16(buf[20+i*2:], v)
	}
	return buf
}

// bgraIconToPNG encodes a premultiplied-BGRA DIB icon buffer of size×size into PNG.
func bgraIconToPNG(bgra []byte, size int) ([]byte, error) {
	if size <= 0 || len(bgra) < size*size*4 {
		return nil, errors.New("invalid icon buffer")
	}
	hasAlpha := false
	for i := 3; i < size*size*4; i += 4 {
		if bgra[i] != 0 {
			hasAlpha = true
			break
		}
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			off := (y*size + x) * 4
			b, g, r, a := bgra[off], bgra[off+1], bgra[off+2], bgra[off+3]
			if !hasAlpha {
				if r == 0 && g == 0 && b == 0 {
					a = 0
				} else {
					a = 255
				}
			} else if a > 0 && a < 255 {
				// Un-premultiply GDI alpha so PNG colors don't darken on edges.
				r = uint8(min(255, int(r)*255/int(a)))
				g = uint8(min(255, int(g)*255/int(a)))
				b = uint8(min(255, int(b)*255/int(a)))
			}
			img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: a})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
