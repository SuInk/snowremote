package platform

import (
	"encoding/json"
	"testing"
)

func TestWindowsRestoreOwnership(t *testing.T) {
	old, next := &winStreamCtrl{}, &winStreamCtrl{}
	f := &phoneFit{owner: old}
	f.end(old, ErrViewerAway)
	f.mu.Lock()
	if f.goHome == nil {
		f.mu.Unlock()
		t.Fatal("no away grace")
	}
	f.owner = next
	f.mu.Unlock()
	f.end(old, ErrViewerStopped)
	if f.owner != next {
		t.Fatal("old stream cleared the new viewer")
	}
	f.end(next, ErrViewerStopped)
	if f.owner != nil || f.goHome != nil {
		t.Fatal("explicit stop left a pending restore")
	}
}

func TestTurnedScreenWindowsLedgerRoundTrip(t *testing.T) {
	orig := turnedScreen{
		Dev:     "DISPLAY1",
		Turned:  true,
		Scaled:  true,
		Steps:   2,
		Virtual: false,
		Windows: []savedWinPlacement{
			encodeWinPlacement(0x1234, 888, winPlacement{
				Flags:   0,
				ShowCmd: 3,
				Min:     [2]int32{-1, -1},
				Max:     [2]int32{-8, -8},
				Normal:  winRect{Left: 100, Top: 80, Right: 1300, Bottom: 900},
			}),
		},
		PID: 1234,
	}
	raw, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	var got turnedScreen
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Windows) != 1 || got.Windows[0].HWND != 0x1234 || got.Windows[0].PID != 888 {
		t.Fatalf("unexpected decoded windows: %+v", got.Windows)
	}
	wp := got.Windows[0].placement()
	if wp.ShowCmd != 3 || wp.Normal != (winRect{Left: 100, Top: 80, Right: 1300, Bottom: 900}) {
		t.Fatalf("unexpected restored placement: %+v", wp)
	}
}
