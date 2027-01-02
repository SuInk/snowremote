//go:build linux && !android

package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

const sampleXRandRQuery = `Screen 0: minimum 320 x 200, current 3840 x 1080, maximum 16384 x 16384
HDMI-1 connected primary 1920x1080+0+0 (normal left inverted right x axis y axis) 527mm x 296mm
   1920x1080     60.00*+  50.00    59.94
   1440x900      59.89
   1280x800      59.81
DP-1 connected 1920x1080+1920+0 (normal left inverted right x axis y axis) 527mm x 296mm
   1920x1080     60.00*+
DP-2 disconnected (normal left inverted right x axis y axis)
`

func TestParseConnectedOutputs(t *testing.T) {
	got := parseConnectedOutputs(sampleXRandRQuery)
	want := []string{"HDMI-1", "DP-1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestParseActiveModeAndHasMode(t *testing.T) {
	if m := parseActiveModeForOutput(sampleXRandRQuery, "HDMI-1"); m != "1920x1080" {
		t.Fatalf("got active mode %q, want 1920x1080", m)
	}
	if !outputHasMode(sampleXRandRQuery, "HDMI-1", "1440x900") {
		t.Fatal("expected HDMI-1 to have 1440x900")
	}
	if outputHasMode(sampleXRandRQuery, "DP-1", "1440x900") {
		t.Fatal("did not expect DP-1 to have 1440x900")
	}
}

func TestParseCVTModeline(t *testing.T) {
	cvtOut := `# 600x1296 59.93 Hz (CVT) hsync: 80.43 kHz; pclk: 64.50 MHz
Modeline "600x1296_60.00"   64.50  600 640 704 808  1296 1299 1309 1342 -hsync +vsync
`
	got := parseCVTModeline(cvtOut)
	if len(got) != 12 || got[0] != "600x1296_60.00" || got[1] != "64.50" || got[11] != "+vsync" {
		t.Fatalf("unexpected modeline tokens: %v", got)
	}
}

func TestX11RestoreOwnership(t *testing.T) {
	// Never run xrandr on the test machine.
	t.Setenv("PATH", t.TempDir())
	p := &linuxProvider{}
	old, next := &x11StreamCtrl{}, &x11StreamCtrl{}
	x := &x11Session{}
	p.fit.owner, p.fit.output = old, "Fake-1"
	p.endDisplayFit(old, x, ErrViewerAway)
	if p.fit.pending == nil || p.fit.output == "" {
		t.Fatal("lost the fitted mode during away grace")
	}
	p.beginDisplayFit(next, StreamOptions{FitWidth: 393, FitHeight: 852})
	p.endDisplayFit(old, x, ErrViewerStopped)
	if p.fit.owner != next || p.fit.pending != nil || p.fit.output == "" {
		t.Fatal("previous stream affected the new viewer")
	}
	p.endDisplayFit(next, x, ErrViewerStopped)
	if p.fit.pending != nil || p.fit.output != "" || p.fit.owner != nil {
		t.Fatal("explicit stop did not clear the fitted display")
	}
}

func TestLinuxDisplayFitNoteRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "xrandr_restore.json")
	want := linuxDisplayFitNote{
		Output:    "HDMI-1",
		OrigMode:  "1920x1080",
		AddedMode: "anyremote_600x1300",
		PID:       4242,
	}
	writeLinuxDisplayFitNote(path, want)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read note: %v", err)
	}
	var got linuxDisplayFitNote
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal note: %v", err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	clearLinuxDisplayFitNote(path)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("note should be deleted, err = %v", err)
	}
}
