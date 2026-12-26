package platform

import "testing"

func TestPhoneScreenSize(t *testing.T) {
	for _, c := range []struct{ w, h, ww, wh int }{
		{393, 852, 600, 1300},  // iPhone, upright
		{852, 393, 1300, 600},  // turned
		{430, 932, 600, 1300},  // a larger one, nearly the same shape
		{390, 700, 600, 1076},  // the picture area above a keyboard row: shorter
		{600, 600, 600, 600},   // square
		{300, 1200, 600, 1600}, // very tall: kept within the virtual screen
		{0, 852, 0, 0},
		{393, -1, 0, 0},
	} {
		w, h := PhoneScreenSize(c.w, c.h)
		if w != c.ww || h != c.wh {
			t.Errorf("PhoneScreenSize(%d, %d) = %d×%d, want %d×%d", c.w, c.h, w, h, c.ww, c.wh)
		}
		if w%2 != 0 || h%2 != 0 {
			t.Errorf("PhoneScreenSize(%d, %d) = %d×%d: odd", c.w, c.h, w, h)
		}
	}
}

func TestFitScreenSizeExact(t *testing.T) {
	for _, c := range []struct{ w, h, ww, wh int }{
		{1440, 900, 1440, 900},
		{1920, 1080, 1920, 1080},
		{1281, 721, 1280, 720},   // even sides
		{3840, 2160, 1920, 1920}, // no more than the virtual screen has
		{320, 200, 560, 560},
		{590, 1190, 590, 1190}, // half an iPhone's pixels
		{0, 900, 0, 0},
	} {
		if w, h := FitScreenSize(c.w, c.h, true); w != c.ww || h != c.wh {
			t.Errorf("FitScreenSize(%d, %d, true) = %d×%d, want %d×%d", c.w, c.h, w, h, c.ww, c.wh)
		}
	}
	if w, h := FitScreenSize(393, 852, false); w != 600 || h != 1300 {
		t.Errorf("a phone's shape = %d×%d", w, h)
	}
}
