package uiapp

import (
	"math"
	"testing"
)

func TestFitVideo(t *testing.T) {
	for _, tc := range []struct{ w, h, want int }{
		{2560, 1440, 4092}, // 16:9 of 4096×2304, less a little
		{1728, 1117, 3560}, // a taller screen: the height counts
		{900, 1600, 1294},
		{3440, 1440, 4096},
		{0, 0, 4096},
	} {
		got := fitVideo(tc.w, tc.h, 4096, 2304)
		if got != tc.want {
			t.Errorf("%d×%d: %d wide, want %d", tc.w, tc.h, got, tc.want)
		}
		if tc.w > 0 && math.Ceil(float64(got)*float64(tc.h)/float64(tc.w)) > 2304 {
			t.Errorf("%d×%d: too tall at %d wide", tc.w, tc.h, got)
		}
	}
	if fitVideo(2560, 1440, 0, 0) != math.MaxInt {
		t.Error("a decoder without a limit was given one")
	}
}
