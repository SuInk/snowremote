package uiapp

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestTrackpadPinchSteps(t *testing.T) {
	var p pinchSteps
	ev := ui.InputEvent{Scale: 1.08, Time: time.Now()}
	if p.take(ev) != 0 || p.take(ev) != 1 {
		t.Fatal("small increments should accumulate to one step")
	}
	ev.Scale = 0.92
	if p.take(ev) != 0 || p.take(ev) != -1 {
		t.Fatal("reversing should start a fresh step")
	}
	ev.Scale = 1.1
	p.take(ev)
	ev.Time = ev.Time.Add(time.Second)
	if p.take(ev) != 0 {
		t.Fatal("new gesture inherited a partial step")
	}
}

func TestTrackpadPageShortcuts(t *testing.T) {
	for _, tc := range []struct {
		key       ui.Key
		pc        bool
		name, mod string
	}{
		{ui.KeyBack, false, "bracketleft", "cmd"},
		{ui.KeyForward, false, "bracketright", "cmd"},
		{ui.KeyBack, true, "left", "alt"},
		{ui.KeyForward, true, "right", "alt"},
	} {
		got := pageShortcut(tc.key, tc.pc)
		if got.Key != tc.name || !slices.Equal(got.Modifiers, []string{tc.mod}) {
			t.Errorf("%+v: got %+v", tc, got)
		}
	}
}

func TestTrackpadDeskPinch(t *testing.T) {
	a := &App{}
	d := &remoteDesk{input: make(chan deskAction, 4)}
	input := func(ev ui.InputEvent) bool { return a.deskInput(d, ev, 800, 400, 400, 200) }
	ev := ui.InputEvent{Kind: ui.InputZoom, X: 600, Y: 100, Scale: 3}
	if !input(ev) || d.zoom != 2 || len(d.input) != 0 {
		t.Fatal("pinch should only enlarge the local picture up to 2x")
	}
	input(ui.InputEvent{Kind: ui.InputPointerDown, X: ev.X, Y: ev.Y})
	if len(d.input) != 1 || d.rx != .75 || d.ry != .25 || input(ev) {
		t.Fatal("pinch moved the click target or zoomed during a drag")
	}
	input(ui.InputEvent{Kind: ui.InputPointerUp, X: ev.X, Y: ev.Y})
	ev.Scale = .4
	if !input(ev) || d.zoom != 1 || d.panX != 0 || d.panY != 0 {
		t.Fatal("pinching in should restore fit")
	}
	if a.deskInput(d, ev, 800, 400, 200, 400) {
		t.Fatal("pinch in letterbox should be ignored")
	}
}
