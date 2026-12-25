package uiapp

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestFitWindow(t *testing.T) {
	for _, c := range []struct {
		area       mygo.Rectangle
		w, h, x, y int
	}{
		{mygo.Rectangle{Y: 25, Width: 1920, Height: 1055}, 1120, 760, 0, 0}, // fits: centered
		{mygo.Rectangle{Width: 1024, Height: 720}, 992, 688, 16, 16},
		{mygo.Rectangle{Width: 1280, Height: 672}, 1120, 640, 80, 16}, // 1920x1080 at 150%
		{mygo.Rectangle{}, 1120, 760, 0, 0},                           // no display known
	} {
		if w, h, x, y := fitWindow(1120, 760, c.area); w != c.w || h != c.h || x != c.x || y != c.y {
			t.Errorf("%+v: got %d×%d at %d,%d, want %d×%d at %d,%d", c.area, w, h, x, y, c.w, c.h, c.x, c.y)
		}
	}
}
