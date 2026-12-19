package uiapp

import (
	"context"
	"image/color"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// soundComputer is a fake computer whose sound is this Mac's real one.
type soundComputer struct {
	*fakeComputer
	real platform.AudioCapturer
}

func (s *soundComputer) StartAudio(ctx context.Context, on func(platform.AudioPacket)) error {
	return s.real.StartAudio(ctx, on)
}

// TestMacClientPlaysSound: with a window of the other computer open the Mac plays its sound, the
// ⋯ menu's switch stops it, and going back to the list stops it too. ANYREMOTE_LIVE_PLAYBACK=1
// (real capture and playback; needs Screen Recording).
func TestMacClientPlaysSound(t *testing.T) {
	if os.Getenv("ANYREMOTE_LIVE_PLAYBACK") == "" {
		t.Skip("set ANYREMOTE_LIVE_PLAYBACK=1")
	}
	realP, err := platform.NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	win := protocol.WindowInfo{WindowID: 701, PID: 9001, AppName: "Music", BundleID: "com.apple.Music",
		Title: "Music", Bounds: protocol.Rect{X: 0, Y: 0, Width: 1200, Height: 800}, Focused: true}
	plat := &soundComputer{newFakeComputer(color.RGBA{40, 90, 160, 255}, win), realP.(platform.AudioCapturer)}
	_, ep := startFakeHost(t, plat)

	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	app.localSoundOK = true
	tt := ui.NewTesterWith(app.View, 1280, 820, ui.TesterOptions{Dark: true})
	pump := func(d time.Duration, cond func() bool) bool {
		end := time.Now().Add(d)
		for time.Now().Before(end) {
			tt.Frame()
			if cond() {
				return true
			}
			time.Sleep(15 * time.Millisecond)
		}
		return cond()
	}
	trustOn(t, app, ep, "886644")
	app.connectToEndpoint(ep)
	if !pump(5*time.Second, func() bool { return app.conn != nil && app.snapshot.Host.HostID != "" }) {
		t.Fatal("not connected")
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = exec.Command("afplay", "/System/Library/Sounds/Submarine.aiff").Run()
		}
	}()

	d0, _, _ := platform.AudioPlaybackStats()
	app.openWindowStream(win, false)
	pump(3*time.Second, func() bool { return false })
	d1, q, playing := platform.AudioPlaybackStats()
	t.Logf("window open: decoded %d, queued %d, playing %v", d1-d0, q, playing)
	if d1-d0 < 50 || !playing {
		t.Fatalf("no sound with the window open: %d decoded, playing %v", d1-d0, playing)
	}

	app.settings.SoundOff = true
	pump(700*time.Millisecond, func() bool { return false })
	d2, _, _ := platform.AudioPlaybackStats()
	pump(time.Second, func() bool { return false })
	d3, _, playing := platform.AudioPlaybackStats()
	t.Logf("switched off: %d more decoded, playing %v", d3-d2, playing)
	if d3 != d2 || playing {
		t.Fatalf("sound went on after switching it off: %d more, playing %v", d3-d2, playing)
	}

	app.settings.SoundOff = false
	pump(2*time.Second, func() bool { return false })
	d4, _, _ := platform.AudioPlaybackStats()
	if d4-d3 < 30 {
		t.Fatalf("sound didn't come back: %d decoded", d4-d3)
	}

	app.leaveStreamToBrowser()
	pump(700*time.Millisecond, func() bool { return false })
	d5, _, _ := platform.AudioPlaybackStats()
	pump(time.Second, func() bool { return false })
	d6, _, playing := platform.AudioPlaybackStats()
	t.Logf("back to the list: %d more decoded, playing %v", d6-d5, playing)
	if d6 != d5 || playing {
		t.Fatalf("sound went on in the list: %d more, playing %v", d6-d5, playing)
	}
}
