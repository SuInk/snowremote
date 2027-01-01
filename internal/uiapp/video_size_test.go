package uiapp

import (
	"math"
	"testing"

	"anyremote/internal/protocol"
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

func TestWindowsDesktopStageWidth(t *testing.T) {
	a := &App{}
	a.snapshot.Host.OS = "windows"
	a.activeWindow = &protocol.WindowInfo{WindowID: protocol.DisplayStreamFlag | 1,
		Bounds: protocol.Rect{Width: 2560, Height: 1440}}
	a.stagePhysW, a.stagePhysH = 1796, 1010
	if got := a.effectiveStreamMaxW(5120); got != 1796 {
		t.Fatalf("full stage: got %d", got)
	}
	// Only the height changes. Sending 1796×1010 now makes the viewer resample the text.
	a.stagePhysH = 942
	for _, tc := range []struct {
		preset      qualityPreset
		limit, want int
	}{
		{qualityAuto, 5120, 1674},
		{qualityHD60, 3840, 3840},
		{qualityDataSaver, 1280, 1280},
		{qualityRetina, 5120, 5120},
		{qualityCustom, 2048, 2048},
	} {
		a.settings.Preset = tc.preset
		if got := a.stageStreamMaxW(tc.limit); got != tc.want {
			t.Errorf("preset %v: got %d, want %d", tc.preset, got, tc.want)
		}
	}
	// macOS displays also fit the contained aspect box once instead of resampling text twice.
	a.snapshot.Host.OS = "darwin"
	a.settings.Preset = qualityAuto
	if got := a.stageStreamMaxW(5120); got != 1674 {
		t.Errorf("darwin display contained width: got %d, want 1674", got)
	}
	a.snapshot.Host.OS = "windows"
	a.settings.Preset = qualityAuto
	a.decodeMaxW = 1280
	if got := a.effectiveStreamMaxW(5120); got != 1280 {
		t.Errorf("decoder limit: got %d", got)
	}
	a.activeWindow.WindowID = 1
	if got := a.stageStreamMaxW(5120); got != 1796 {
		t.Errorf("individual window: got %d", got)
	}
}

func TestWindowsDesktopNativeFrame(t *testing.T) {
	for _, sc := range []float64{1, 1.25, 2} {
		box, ok := nativeFrameBox(1796, 943, 1674, 942, sc)
		if !ok || math.Round(float64(box.X)*sc) != 61 || math.Round(float64(box.W)*sc) != 1674 || math.Round(float64(box.H)*sc) != 942 {
			t.Fatalf("scale %g: got %v, snapped %v", sc, box, ok)
		}
		x, y := unmapContainedCoords(.75, .25, box.W, box.H, 1674, 942)
		rx, ry, inside := mapContainedCoords(x, y, box.W, box.H, 1674, 942)
		if !inside || math.Abs(rx-.75) > 1e-6 || math.Abs(ry-.25) > 1e-6 {
			t.Errorf("scale %g: pointer at %v,%v", sc, rx, ry)
		}
	}
	for _, frame := range [][2]int{{1796, 1010}, {1280, 720}, {0, 0}} {
		if _, ok := nativeFrameBox(1796, 943, frame[0], frame[1], 1); ok {
			t.Errorf("should still fit %v to the stage", frame)
		}
	}
}

func TestStreamCodecAndFPSOverrides(t *testing.T) {
	a := &App{settings: defaultUserSettings()}
	if fps, maxW, qual, adaptive, _, _ := a.presetParams(); !adaptive || maxW != 5120 || qual != 94 || fps < 60 {
		t.Fatalf("auto preset: fps=%d maxW=%d qual=%d adaptive=%v", fps, maxW, qual, adaptive)
	}
	if a.streamLocksResolution() {
		t.Fatal("auto preset should not lock resolution")
	}
	a.settings.Preset = qualityRetina
	if !a.streamLocksResolution() {
		t.Fatal("original preset should lock resolution and drop FPS first on congestion")
	}
	a.settings.StreamFPS = 30
	if fps, _, _, _, _, _ := a.presetParams(); fps != 30 {
		t.Fatalf("expected 30 FPS override, got %d", fps)
	}
	if a.streamBoostAllowed() {
		t.Fatal("30 FPS override should disable >60 FPS boost")
	}
	a.settings.StreamFPS = 60
	a.settings.Preset = qualityDataSaver
	if fps, maxW, _, adaptive, _, _ := a.presetParams(); fps != 60 || maxW != 1280 || adaptive {
		t.Fatalf("data saver + 60 FPS override: fps=%d maxW=%d adaptive=%v", fps, maxW, adaptive)
	}
	a.settings.StreamCodec = "h264"
	if a.wantFullColorVideo() {
		t.Fatal("explicit H.264 must not request 4:4:4 full chroma")
	}
}
