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

func TestFitAfterDisplayChange(t *testing.T) {
	area := mygo.Rectangle{Width: 800, Height: 560}
	for _, tc := range []struct{ window, area, want mygo.Rectangle }{
		{mygo.Rectangle{X: 80, Y: 100, Width: 1120, Height: 760}, area, area},
		{mygo.Rectangle{X: 150, Y: 120, Width: 720, Height: 460}, area, mygo.Rectangle{X: 80, Y: 100, Width: 720, Height: 460}},
		{mygo.Rectangle{X: -840, Y: 40, Width: 760, Height: 420}, mygo.Rectangle{X: -800, Width: 800, Height: 560}, mygo.Rectangle{X: -800, Y: 40, Width: 760, Height: 420}},
		{area, mygo.Rectangle{}, area},
	} {
		if got := fitAfterDisplayChange(tc.window, tc.area); got != tc.want {
			t.Errorf("fit %+v in %+v: got %+v, want %+v", tc.window, tc.area, got, tc.want)
		}
	}
}
