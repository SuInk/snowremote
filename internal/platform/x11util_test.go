package platform

import (
	"strings"
	"testing"
)

func TestX11KeysymForRune(t *testing.T) {
	for _, c := range []struct {
		r    rune
		want uint32
	}{
		{'a', 'a'}, {'Z', 'Z'}, {' ', ' '}, {'~', '~'},
		{'é', 0xe9},                // Latin-1: itself
		{'中', 0x01000000 | 0x4e2d}, // Unicode keysym
		{'😀', 0x01000000 | 0x1f600},
		{'\n', xkReturn}, {'\t', xkTab},
		{0x01, 0},
	} {
		if got := x11KeysymForRune(c.r); got != c.want {
			t.Errorf("x11KeysymForRune(%q) = %#x, want %#x", c.r, got, c.want)
		}
	}
}

func TestX11KeysymForName(t *testing.T) {
	for _, c := range []struct {
		name string
		want uint32
	}{
		{"enter", xkReturn}, {"Return", xkReturn}, {"escape", xkEscape}, {"esc", xkEscape},
		{"shift", xkShiftL}, {"ctrl", xkControlL}, {"alt", xkAltL}, {"meta", xkSuperL}, {"cmd", xkControlL},
		{"up", xkUp}, {"arrowleft", xkLeft}, {"pagedown", xkPageDown},
		{"f1", xkF1}, {"F12", xkF1 + 11}, {"k", 'k'}, {"K", 'k'}, {"?", '?'}, {"slash", '/'},
		{"space", ' '}, {"backspace", xkBackSpace}, {"delete", xkDelete},
	} {
		got, ok := x11KeysymForName(c.name)
		if !ok || got != c.want {
			t.Errorf("x11KeysymForName(%q) = %#x, %v; want %#x", c.name, got, ok, c.want)
		}
	}
	for _, bad := range []string{"", "f0", "f99", "nosuchkey"} {
		if _, ok := x11KeysymForName(bad); ok {
			t.Errorf("x11KeysymForName(%q) should not be known", bad)
		}
	}
	// Every Mac key code the clients may send has a name the host knows.
	for code, name := range macKeyNames {
		if _, ok := x11KeysymForName(name); !ok {
			t.Errorf("Mac key code %d (%q) has no keysym", code, name)
		}
	}
}

func TestX11ModifierKeysyms(t *testing.T) {
	got := x11ModifierKeysyms([]string{"cmd", "ctrl", "Shift", "alt", "super", "bogus"})
	want := []uint32{xkControlL, xkShiftL, xkAltL, xkSuperL}
	if len(got) != len(want) {
		t.Fatalf("got %x, want %x", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %x, want %x", got, want)
		}
	}
}

func TestX11WheelClicks(t *testing.T) {
	n, carry := x11WheelClicks(100, 0)
	if n != 2 || carry != 20 {
		t.Fatalf("100px = %d clicks, carry %v", n, carry)
	}
	n, carry = x11WheelClicks(20, carry)
	if n != 1 || carry != 0 {
		t.Fatalf("20px + 20 carried = %d clicks, carry %v", n, carry)
	}
	if n, _ := x11WheelClicks(-12, 0); n != -1 {
		t.Fatalf("a small flick down = %d clicks, want -1", n)
	}
	if n, c := x11WheelClicks(3, 0); n != 0 || c != 3 {
		t.Fatalf("3px = %d clicks carry %v, want 0, 3", n, c)
	}
}

func TestFitWidth(t *testing.T) {
	for _, c := range []struct{ w, h, max, ww, wh int }{
		{1920, 1080, 960, 960, 540},
		{800, 600, 1920, 800, 600},
		{800, 600, 0, 800, 600},
		{1000, 1, 10, 10, 1},
		{0, 5, 10, 0, 0},
	} {
		if w, h := fitWidth(c.w, c.h, c.max); w != c.ww || h != c.wh {
			t.Errorf("fitWidth(%d,%d,%d) = %d×%d, want %d×%d", c.w, c.h, c.max, w, h, c.ww, c.wh)
		}
	}
}

func TestScaleToRGBA(t *testing.T) {
	// 4×2 BGRX: left half pure red, right half pure blue.
	w, h := 4, 2
	src := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p := src[(y*w+x)*4:]
			if x < 2 {
				p[2] = 255 // red
			} else {
				p[0] = 255 // blue
			}
		}
	}
	lay := pixelLayoutFromMasks(0xff0000, 0xff00, 0xff)
	same := scaleToRGBA(src, w, h, w*4, lay, w, h)
	if r, g, b, a := same.Pix[0], same.Pix[1], same.Pix[2], same.Pix[3]; r != 255 || g != 0 || b != 0 || a != 255 {
		t.Fatalf("1:1 first pixel = %d,%d,%d,%d", r, g, b, a)
	}
	small := scaleToRGBA(src, w, h, w*4, lay, 2, 1)
	if small.Pix[0] != 255 || small.Pix[2] != 0 || small.Pix[4] != 0 || small.Pix[6] != 255 {
		t.Fatalf("half size = %v", small.Pix)
	}
	one := scaleToRGBA(src, w, h, w*4, lay, 1, 1)
	if one.Pix[0] != 127 || one.Pix[2] != 127 {
		t.Fatalf("one pixel = %v, want the average", one.Pix)
	}
	// RGBX visuals put red in the low byte.
	if l := pixelLayoutFromMasks(0xff, 0xff00, 0xff0000); l != (pixelLayout{0, 1, 2}) {
		t.Fatalf("RGBX layout = %+v", l)
	}
}

func TestDrawCursor(t *testing.T) {
	w, h := 4, 4
	pix := make([]byte, w*h*4)
	lay := pixelLayout{2, 1, 0}
	// A 2×2 cursor: opaque white top-left, half-transparent (premultiplied) black, clear, white.
	cur := []uint32{0xffffffff, 0x80000000, 0x00000000, 0xffffffff}
	drawCursor(pix, w, h, w*4, lay, cur, 2, 2, 3, 3, 0, 0) // at the bottom-right corner: clipped
	at := func(x, y int) []byte { return pix[(y*w+x)*4 : (y*w+x)*4+3] }
	if p := at(3, 3); p[0] != 255 || p[1] != 255 || p[2] != 255 {
		t.Fatalf("cursor pixel = %v", p)
	}
	drawCursor(pix, w, h, w*4, lay, cur, 2, 2, 1, 1, 1, 1) // hotspot 1,1 at 1,1: starts at 0,0
	if p := at(0, 0); p[0] != 255 {
		t.Fatalf("hotspot: %v", p)
	}
	if p := at(0, 1); p[0] != 0 {
		t.Fatalf("a clear cursor pixel changed the picture: %v", p)
	}
}

func TestIntersect(t *testing.T) {
	if x, y, w, h := intersect(-10, 5, 100, 100, 50, 50); x != 0 || y != 5 || w != 50 || h != 45 {
		t.Fatalf("got %d,%d %d×%d", x, y, w, h)
	}
	if _, _, w, _ := intersect(60, 0, 10, 10, 50, 50); w != 0 {
		t.Fatal("a rectangle off the screen should be empty")
	}
}

func TestEWMHData(t *testing.T) {
	d := ewmhMoveResizeData(800, 600)
	if d[0] != 1<<10|1<<11|2<<12 || d[3] != 800 || d[4] != 600 {
		t.Fatalf("_NET_MOVERESIZE_WINDOW data = %v", d)
	}
	if a := ewmhActiveWindowData(42); a[0] != 2 || a[2] != 42 {
		t.Fatalf("_NET_ACTIVE_WINDOW data = %v", a)
	}
}

func TestWMClassAppName(t *testing.T) {
	if n := wmClassAppName([]byte("xterm\x00XTerm\x00")); n != "XTerm" {
		t.Fatalf("got %q", n)
	}
	if n := wmClassAppName([]byte("solo\x00")); n != "solo" {
		t.Fatalf("got %q", n)
	}
	if n := wmClassAppName(nil); n != "" {
		t.Fatalf("got %q", n)
	}
}

func TestX11NoGUIReason(t *testing.T) {
	if r := x11NoGUIReason(":0", "wayland-0"); r != "" {
		t.Fatalf("XWayland has X11: %q", r)
	}
	if r := x11NoGUIReason("", "wayland-0"); !strings.Contains(r, "Wayland 屏幕采集不可用") {
		t.Fatalf("Wayland: %q", r)
	}
	if r := x11NoGUIReason("", ""); !strings.Contains(r, "DISPLAY") {
		t.Fatalf("no display: %q", r)
	}
}

func TestX11KeymapLookup(t *testing.T) {
	// Keycodes 8..11, 2 keysyms each: a/A, 1/!, empty, empty.
	table := []uint32{'a', 'A', '1', '!', 0, 0, 0, 0}
	if kc, shift, ok := x11Lookup(table, 2, 8, 'A'); !ok || kc != 8 || !shift {
		t.Fatalf("A: %d %v %v", kc, shift, ok)
	}
	if kc, shift, ok := x11Lookup(table, 2, 8, '1'); !ok || kc != 9 || shift {
		t.Fatalf("1: %d %v %v", kc, shift, ok)
	}
	if _, _, ok := x11Lookup(table, 2, 8, 0x01004e2d); ok {
		t.Fatal("中 is not on this keyboard")
	}
	sp := x11SpareKeycodes(table, 2, 8, 8)
	if len(sp) != 2 || sp[0] != 11 || sp[1] != 10 {
		t.Fatalf("spare keycodes = %v", sp)
	}
	if sp := x11SpareKeycodes(table, 2, 8, 1); len(sp) != 1 {
		t.Fatalf("at most 1: %v", sp)
	}
}

func TestDecodeNetWMIconAndFileURIList(t *testing.T) {
	// Two icon frames: 2×2 and 4×4; asking for targetSize=4 should pick the 4×4 frame.
	cards := []uint32{
		2, 2, 0xff112233, 0xff112233, 0xff112233, 0xff112233,
		4, 4,
		0xffff0000, 0xff00ff00, 0xff0000ff, 0xffffffff,
		0xffff0000, 0xff00ff00, 0xff0000ff, 0xffffffff,
		0xffff0000, 0xff00ff00, 0xff0000ff, 0xffffffff,
		0xffff0000, 0xff00ff00, 0xff0000ff, 0xffffffff,
	}
	pngBytes, err := decodeNetWMIconPNG(cards, 4)
	if err != nil || len(pngBytes) < 16 || string(pngBytes[1:4]) != "PNG" {
		t.Fatalf("decodeNetWMIconPNG failed: len=%d err=%v", len(pngBytes), err)
	}

	uriList, gnome := formatLinuxFileURIList([]string{"/home/user/My File.txt"})
	if !strings.Contains(uriList, "file:///home/user/My%20File.txt\r\n") {
		t.Fatalf("unexpected uriList: %q", uriList)
	}
	if !strings.HasPrefix(gnome, "copy\nfile:///home/user/My%20File.txt") {
		t.Fatalf("unexpected gnomeCopied: %q", gnome)
	}
}
