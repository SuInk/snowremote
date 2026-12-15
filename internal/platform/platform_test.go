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
