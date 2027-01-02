package platform

// Platform-independent parts of the Linux X11 host (provider_linux.go): picture scaling, key names to
// X keysyms, and the EWMH requests' data. They build everywhere so their tests run on any machine.

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/url"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// X keysyms the host presses by name.
const (
	xkBackSpace = 0xff08
	xkTab       = 0xff09
	xkReturn    = 0xff0d
	xkEscape    = 0xff1b
	xkHome      = 0xff50
	xkLeft      = 0xff51
	xkUp        = 0xff52
	xkRight     = 0xff53
	xkDown      = 0xff54
	xkPageUp    = 0xff55
	xkPageDown  = 0xff56
	xkEnd       = 0xff57
	xkF1        = 0xffbe
	xkShiftL    = 0xffe1
	xkControlL  = 0xffe3
	xkAltL      = 0xffe9
	xkSuperL    = 0xffeb
	xkDelete    = 0xffff
)

// x11KeysymForRune is the keysym that types r: Latin-1 characters are their own keysym, every other
// character is 0x01000000 + its code point (X's Unicode keysyms), control characters are keys.
func x11KeysymForRune(r rune) uint32 {
	switch r {
	case '\n', '\r':
		return xkReturn
	case '\t':
		return xkTab
	case '\b':
		return xkBackSpace
	case 0x1b:
		return xkEscape
	case 0x7f:
		return xkDelete
	}
	if (r >= 0x20 && r <= 0x7e) || (r >= 0xa0 && r <= 0xff) {
		return uint32(r)
	}
	if r < 0x20 || r == utf8.RuneError || r > 0x10ffff {
		return 0
	}
	return 0x01000000 | uint32(r)
}

// x11KeysymForName is the keysym of a key as the clients name it (protocol.InputEvent.Key: "enter",
// "escape", "k", "up", "f5", "?"), the same names the Mac host knows.
func x11KeysymForName(name string) (uint32, bool) {
	n := strings.ToLower(name)
	switch n {
	case "shift":
		return xkShiftL, true
	case "ctrl", "control", "cmd", "command":
		return xkControlL, true
	case "alt", "option", "opt":
		return xkAltL, true
	case "meta", "super", "win":
		return xkSuperL, true
	case "return", "enter":
		return xkReturn, true
	case "tab":
		return xkTab, true
	case "space", " ":
		return ' ', true
	case "backspace":
		return xkBackSpace, true
	case "delete", "forwarddelete":
		return xkDelete, true
	case "escape", "esc":
		return xkEscape, true
	case "home":
		return xkHome, true
	case "end":
		return xkEnd, true
	case "pageup":
		return xkPageUp, true
	case "pagedown":
		return xkPageDown, true
	case "left", "arrowleft":
		return xkLeft, true
	case "right", "arrowright":
		return xkRight, true
	case "up", "arrowup":
		return xkUp, true
	case "down", "arrowdown":
		return xkDown, true
	case "equal":
		return '=', true
	case "minus":
		return '-', true
	case "bracketleft":
		return '[', true
	case "bracketright":
		return ']', true
	case "quote":
		return '\'', true
	case "semicolon":
		return ';', true
	case "backslash":
		return '\\', true
	case "comma":
		return ',', true
	case "slash":
		return '/', true
	case "period":
		return '.', true
	case "backquote":
		return '`', true
	}
	if len(n) >= 2 && len(n) <= 3 && n[0] == 'f' {
		k := 0
		for _, c := range n[1:] {
			if c < '0' || c > '9' {
				k = -1
				break
			}
			k = k*10 + int(c-'0')
		}
		if k >= 1 && k <= 24 {
			return uint32(xkF1 + k - 1), true
		}
	}
	// One character: the key that types it. A letter is its lower case key, as on the Mac (shift
	// comes with the modifiers).
	rs := []rune(name)
	if len(rs) == 1 {
		r := rs[0]
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		if ks := x11KeysymForRune(r); ks != 0 {
			return ks, true
		}
	}
	return 0, false
}

// macKeyNames are the Mac's virtual key codes (InputEvent.KeyCode, sent when there is no key name)
// as key names, the reverse of the Mac host's table.
var macKeyNames = map[uint16]string{
	36: "return", 48: "tab", 49: "space", 51: "backspace", 117: "delete", 53: "escape",
	115: "home", 116: "pageup", 119: "end", 121: "pagedown",
	123: "left", 124: "right", 125: "down", 126: "up",
	122: "f1", 120: "f2", 99: "f3", 118: "f4", 96: "f5", 97: "f6", 98: "f7", 100: "f8",
	101: "f9", 109: "f10", 103: "f11", 111: "f12",
	0: "a", 1: "s", 2: "d", 3: "f", 4: "h", 5: "g", 6: "z", 7: "x", 8: "c", 9: "v", 11: "b",
	12: "q", 13: "w", 14: "e", 15: "r", 16: "y", 17: "t", 18: "1", 19: "2", 20: "3", 21: "4",
	22: "6", 23: "5", 24: "=", 25: "9", 26: "7", 27: "-", 28: "8", 29: "0", 30: "]", 31: "o",
	32: "u", 33: "[", 34: "i", 35: "p", 37: "l", 38: "j", 39: "'", 40: "k", 41: ";", 42: "\\",
	43: ",", 44: "/", 45: "n", 46: "m", 47: ".", 50: "`",
}

// x11ModifierKeysyms are the modifier keys to hold for the clients' modifier names. The clients
// speak the Mac's shortcuts, so "cmd" is Control here (cmd+c copies, cmd+v pastes); "super"/"meta"
// is the Super key.
func x11ModifierKeysyms(mods []string) []uint32 {
	var out []uint32
	add := func(ks uint32) {
		for _, k := range out {
			if k == ks {
				return
			}
		}
		out = append(out, ks)
	}
	for _, m := range mods {
		switch strings.ToLower(m) {
		case "cmd", "command", "ctrl", "control":
			add(xkControlL)
		case "super", "meta", "win":
			add(xkSuperL)
		case "alt", "option", "opt":
			add(xkAltL)
		case "shift":
			add(xkShiftL)
		}
	}
	return out
}

// scrollPixelsPerClick is how many of the clients' scroll pixels (as the Mac takes them) one X
// wheel click is.
const scrollPixelsPerClick = 40.0

// x11WheelClicks takes a scroll of d pixels plus what was left over from the last one, and says how
// many wheel clicks to send (positive: up/left, the Mac's sign) and what is left over.
func x11WheelClicks(d, carry float64) (int, float64) {
	t := d + carry
	n := int(t / scrollPixelsPerClick)
	if n == 0 && d != 0 && carry == 0 && abs(d) >= scrollPixelsPerClick/4 {
		// A small flick still moves: one click, nothing carried.
		if d > 0 {
			return 1, 0
		}
		return -1, 0
	}
	return n, t - float64(n)*scrollPixelsPerClick
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// fitWidth is the size a w×h picture is sent at when it may be at most maxW wide: the same shape,
// never larger than it is.
func fitWidth(w, h, maxW int) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	if maxW <= 0 || w <= maxW {
		return w, h
	}
	nh := int(float64(h)*float64(maxW)/float64(w) + 0.5)
	return maxW, max(1, nh)
}

// pixelLayout says where the red, green and blue bytes are in a 32-bit X pixel stored little-end
// first (the visual's masks: 0xff0000 red is byte 2).
type pixelLayout struct{ r, g, b int }

func pixelLayoutFromMasks(red, green, blue uint32) pixelLayout {
	at := func(m uint32) int {
		switch m {
		case 0xff:
			return 0
		case 0xff00:
			return 1
		case 0xff0000:
			return 2
		case 0xff000000:
			return 3
		}
		return -1
	}
	l := pixelLayout{at(red), at(green), at(blue)}
	if l.r < 0 || l.g < 0 || l.b < 0 {
		return pixelLayout{2, 1, 0} // the usual BGRX
	}
	return l
}

// scaleToRGBA turns a w×h picture of 32-bit X pixels (stride bytes a row) into a dw×dh RGBA one,
// averaging the pixels each new one covers, so text stays legible when it shrinks.
func scaleToRGBA(src []byte, w, h, stride int, lay pixelLayout, dw, dh int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if w <= 0 || h <= 0 || dw <= 0 || dh <= 0 {
		return dst
	}
	if dw == w && dh == h {
		for y := 0; y < h; y++ {
			s := src[y*stride : y*stride+w*4]
			d := dst.Pix[y*dst.Stride : y*dst.Stride+w*4]
			for x := 0; x < w; x++ {
				p := s[x*4 : x*4+4 : x*4+4]
				q := d[x*4 : x*4+4 : x*4+4]
				q[0], q[1], q[2], q[3] = p[lay.r], p[lay.g], p[lay.b], 0xff
			}
		}
		return dst
	}
	// Each destination column covers source columns [xs[i], xs[i+1]); rows likewise.
	xs := make([]int, dw+1)
	for i := range xs {
		xs[i] = min(w, i*w/dw)
	}
	for y := 0; y < dh; y++ {
		y0, y1 := y*h/dh, (y+1)*h/dh
		if y1 <= y0 {
			y1 = y0 + 1
		}
		y1 = min(y1, h)
		d := dst.Pix[y*dst.Stride:]
		for x := 0; x < dw; x++ {
			x0, x1 := xs[x], xs[x+1]
			if x1 <= x0 {
				x1 = min(w, x0+1)
			}
			var r, g, b, n uint32
			for sy := y0; sy < y1; sy++ {
				row := src[sy*stride:]
				for sx := x0; sx < x1; sx++ {
					p := row[sx*4 : sx*4+4 : sx*4+4]
					r += uint32(p[lay.r])
					g += uint32(p[lay.g])
					b += uint32(p[lay.b])
					n++
				}
			}
			if n == 0 {
				n = 1
			}
			q := d[x*4 : x*4+4 : x*4+4]
			q[0], q[1], q[2], q[3] = uint8(r/n), uint8(g/n), uint8(b/n), 0xff
		}
	}
	return dst
}

// drawCursor lays a cursor picture (premultiplied ARGB words, cw×ch, the hotspot at hx,hy, the
// pointer at px,py in picture coordinates) over a picture of 32-bit X pixels.
func drawCursor(pix []byte, w, h, stride int, lay pixelLayout, cur []uint32, cw, ch, px, py, hx, hy int) {
	ox, oy := px-hx, py-hy
	for cy := 0; cy < ch; cy++ {
		y := oy + cy
		if y < 0 || y >= h {
			continue
		}
		for cx := 0; cx < cw; cx++ {
			x := ox + cx
			if x < 0 || x >= w || cy*cw+cx >= len(cur) {
				continue
			}
			c := cur[cy*cw+cx]
			a := c >> 24
			if a == 0 {
				continue
			}
			p := pix[y*stride+x*4 : y*stride+x*4+4 : y*stride+x*4+4]
			blend := func(i int, s uint32) {
				p[i] = uint8(s + uint32(p[i])*(255-a)/255)
			}
			blend(lay.r, (c>>16)&0xff)
			blend(lay.g, (c>>8)&0xff)
			blend(lay.b, c&0xff)
		}
	}
}

// intersect clips the rectangle x,y,w,h to 0,0,sw,sh.
func intersect(x, y, w, h, sw, sh int) (int, int, int, int) {
	x0, y0 := max(x, 0), max(y, 0)
	x1, y1 := min(x+w, sw), min(y+h, sh)
	if x1 <= x0 || y1 <= y0 {
		return 0, 0, 0, 0
	}
	return x0, y0, x1 - x0, y1 - y0
}

// ewmhMoveResizeData is _NET_MOVERESIZE_WINDOW's data for a new size (gravity unchanged, the request
// from a pager-like tool, width and height set).
func ewmhMoveResizeData(width, height int) [5]uint32 {
	const flags = 1<<10 | 1<<11 | 2<<12
	return [5]uint32{flags, 0, 0, uint32(width), uint32(height)}
}

// ewmhActiveWindowData is _NET_ACTIVE_WINDOW's data: a request from a pager-like tool (source 2,
// which window managers obey without focus-stealing checks).
func ewmhActiveWindowData(current uint32) [5]uint32 {
	return [5]uint32{2, 0, current, 0, 0}
}

// splitNulStrings splits a property of NUL-ended strings (WM_CLASS).
func splitNulStrings(b []byte) []string {
	var out []string
	for len(b) > 0 {
		i := 0
		for i < len(b) && b[i] != 0 {
			i++
		}
		out = append(out, string(b[:i]))
		if i == len(b) {
			break
		}
		b = b[i+1:]
	}
	return out
}

// wmClassAppName is the app's name from WM_CLASS (instance, class): the class, as desktops show it.
func wmClassAppName(wmClass []byte) string {
	parts := splitNulStrings(wmClass)
	if len(parts) >= 2 && parts[1] != "" {
		return parts[1]
	}
	if len(parts) >= 1 {
		return parts[0]
	}
	return ""
}

// x11NoGUIReason is why a Linux host has no screen to show, from its environment.
func x11NoGUIReason(display, waylandDisplay string) string {
	if display != "" {
		return ""
	}
	if waylandDisplay != "" {
		return "Wayland 屏幕采集不可用：请确认合成器允许截图且已安装兼容的截图工具（如 Sway 的 grim），或切换至 Xorg。终端和文件传输仍可使用"
	}
	return "没有图形界面：$DISPLAY 为空，只能用终端。要看画面，请设置 DISPLAY（和 XAUTHORITY）指向一个 X11 服务器"
}

// x11Lookup finds the keycode that types keysym ks in a core keyboard map (per keysyms a keycode,
// from keycode minKC), and whether shift must be held for it.
func x11Lookup(table []uint32, per int, minKC byte, ks uint32) (byte, bool, bool) {
	if per == 0 {
		return 0, false, false
	}
	n := len(table) / per
	for shiftLevel := 0; shiftLevel < min(2, per); shiftLevel++ {
		for i := 0; i < n; i++ {
			if table[i*per+shiftLevel] == ks {
				return minKC + byte(i), shiftLevel == 1, true
			}
		}
	}
	return 0, false, false
}

// x11SpareKeycodes are up to most keycodes with nothing on them, to lend to characters the map lacks.
func x11SpareKeycodes(table []uint32, per int, minKC byte, most int) []byte {
	var out []byte
	if per == 0 {
		return nil
	}
	// From the top: the high keycodes are the ones no real keyboard has.
	for i := len(table)/per - 1; i >= 0 && len(out) < most; i-- {
		empty := true
		for _, k := range table[i*per : (i+1)*per] {
			if k != 0 {
				empty = false
				break
			}
		}
		if empty {
			out = append(out, minKC+byte(i))
		}
	}
	return out
}

// decodeNetWMIconPNG picks the best icon from EWMH _NET_WM_ICON ARGB32 cardinals and encodes PNG.
func decodeNetWMIconPNG(cardinals []uint32, targetSize int) ([]byte, error) {
	if targetSize <= 0 {
		targetSize = 64
	}
	bestOff, bestW, bestH, bestScore := -1, 0, 0, 1<<30
	for i := 0; i+2 <= len(cardinals); {
		w, h := int(cardinals[i]), int(cardinals[i+1])
		n := w * h
		if w <= 0 || h <= 0 || w > 1024 || h > 1024 || i+2+n > len(cardinals) {
			break
		}
		diff := w - targetSize
		score := diff
		if diff < 0 {
			score = -diff * 4 // prefer downscaling over upscaling
		}
		if score < bestScore {
			bestScore = score
			bestOff, bestW, bestH = i+2, w, h
		}
		i += 2 + n
	}
	if bestOff < 0 {
		return nil, errors.New("no valid _NET_WM_ICON frame")
	}
	img := image.NewNRGBA(image.Rect(0, 0, bestW, bestH))
	src := cardinals[bestOff : bestOff+bestW*bestH]
	for y := 0; y < bestH; y++ {
		for x := 0; x < bestW; x++ {
			px := src[y*bestW+x]
			img.SetNRGBA(x, y, color.NRGBA{
				A: uint8(px >> 24),
				R: uint8(px >> 16),
				G: uint8(px >> 8),
				B: uint8(px),
			})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// formatLinuxFileURIList formats local absolute paths into freedesktop text/uri-list and gnome-copied-files payloads.
func formatLinuxFileURIList(paths []string) (uriList string, gnomeCopied string) {
	var uris []string
	for _, p := range paths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		u := url.URL{Scheme: "file", Path: filepath.ToSlash(p)}
		uris = append(uris, u.String())
	}
	if len(uris) == 0 {
		return "", ""
	}
	return strings.Join(uris, "\r\n") + "\r\n", "copy\n" + strings.Join(uris, "\n")
}
