package uiapp

import (
	"context"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// brokenVideo is a computer whose video can't be decoded here; its JPEG pictures can.
type brokenVideo struct {
	*fakeComputer
	sawH264 atomic.Bool
	sawHEVC atomic.Bool
}

func (f *brokenVideo) StartWindowStream(ctx context.Context, opts platform.StreamOptions, onFrame func(platform.CapturedFrame)) (platform.StreamController, error) {
	if !protocol.IsVideo(opts.Codec) && opts.Codec != protocol.CodecHEVC444 {
		return f.fakeComputer.StartWindowStream(ctx, opts, onFrame)
	}
	codec := uint8(protocol.CodecHEVC)
	data := []byte{0, 0, 0, 1, 0x28, 0x01, 0xde, 0xad}
	if opts.Codec == protocol.CodecH264 {
		f.sawH264.Store(true)
		codec = protocol.CodecH264
		data = []byte{0, 0, 0, 1, 0x65, 0xde, 0xad}
	} else {
		f.sawHEVC.Store(true)
	}
	go func() {
		tk := time.NewTicker(20 * time.Millisecond)
		defer tk.Stop()
		for {
			onFrame(platform.CapturedFrame{Codec: codec, WindowID: opts.WindowID, Width: 320, Height: 200, Keyframe: true,
				TimestampUs: uint64(time.Now().UnixMicro()), Data: data})
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
			}
		}
	}()
	return fakeStreamCtrl{}, nil
}

// Video that can't be decoded doesn't leave the window loading: the pictures come as JPEG, and the
// window takes the mouse.
func TestVideoFallsBackToPictures(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a host")
	}
	// FFmpeg caches its decoder list per process. Use a stub that fails immediately
	// instead of waiting five seconds for every malformed keyframe on Linux.
	caps := os.Getenv("SNOWREMOTE_TEST_DECODERS")
	if runtime.GOOS == "linux" && caps == "" {
		for _, decoders := range []string{" V....D libopenh264 (codec h264)", " VFS..D hevc HEVC", " VFS..D h264 AVC\n VFS..D hevc HEVC"} {
			dir := t.TempDir()
			script := `#!/bin/sh
[ "$2" = "-decoders" ] || exit 1
echo "$SNOWREMOTE_TEST_DECODERS"
`
			if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(script), 0755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestVideoFallsBackToPictures$")
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "SNOWREMOTE_TEST_DECODERS="+decoders)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("decoders %q: %v: %s", decoders, err, out)
			}
		}
		return
	}
	if !platform.CanDecodeVideo() {
		if caps != "" {
			t.Fatal("test decoder was not detected")
		}
		t.Skip("no video decoder here: pictures are JPEG anyway")
	}
	win := protocol.WindowInfo{WindowID: 701, PID: 9001, AppName: "Safari", BundleID: "com.apple.Safari", Title: "首页", Bounds: protocol.Rect{Width: 1600, Height: 1000}}
	plat := &brokenVideo{fakeComputer: newFakeComputer(color.RGBA{40, 90, 160, 255}, win)}
	_, ep := startFakeHost(t, plat)
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.cleanup)
	tt := ui.NewTesterWith(app.View, 1000, 600, ui.TesterOptions{Dark: true})
	trustOn(t, app, ep, "886644")
	app.connectToEndpoint(ep)
	if !pump(t, tt, 5*time.Second, func() bool { return app.conn != nil && len(app.snapshot.Apps) > 0 }) {
		t.Fatal("not connected")
	}
	app.openWindowStream(win)
	if app.activeStreamCodec == "" {
		t.Fatal("video was not asked for first")
	}
	if !pump(t, tt, 10*time.Second, func() bool { return app.streamBitmap != nil && app.lastFrameW == 320 }) {
		t.Fatalf("still loading: codec %q, gave up video %v", app.activeStreamCodec, app.cantVideo)
	}
	if app.activeStreamCodec != "" || !app.cantVideo {
		t.Fatalf("codec %q, gave up video %v", app.activeStreamCodec, app.cantVideo)
	}
	if caps != "" {
		if plat.sawH264.Load() != strings.Contains(caps, "h264") || plat.sawHEVC.Load() != strings.Contains(caps, "hevc") {
			t.Fatalf("requested H.264=%v HEVC=%v for %q", plat.sawH264.Load(), plat.sawHEVC.Load(), caps)
		}
	}
	tt.Frame()
	tt.ClickAt(700, 350)
	if !pump(t, tt, 3*time.Second, func() bool {
		for _, ev := range plat.got() {
			if ev.Kind == protocol.InputMouseDown {
				return true
			}
		}
		return false
	}) {
		t.Fatalf("the click did not reach the computer: %+v", plat.got())
	}
}
