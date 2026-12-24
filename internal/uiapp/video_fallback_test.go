package uiapp

import (
	"context"
	"image/color"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// brokenVideo is a computer whose video can't be decoded here; its JPEG pictures can.
type brokenVideo struct{ *fakeComputer }

func (f brokenVideo) StartWindowStream(ctx context.Context, opts platform.StreamOptions, onFrame func(platform.CapturedFrame)) (platform.StreamController, error) {
	if !protocol.IsVideo(opts.Codec) && opts.Codec != protocol.CodecHEVC444 {
		return f.fakeComputer.StartWindowStream(ctx, opts, onFrame)
	}
	go func() {
		tk := time.NewTicker(20 * time.Millisecond)
		defer tk.Stop()
		for {
			onFrame(platform.CapturedFrame{Codec: protocol.CodecHEVC, WindowID: opts.WindowID, Width: 320, Height: 200, Keyframe: true,
				TimestampUs: uint64(time.Now().UnixMicro()), Data: []byte{0, 0, 0, 1, 0x28, 0x01, 0xde, 0xad}})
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
	if !platform.CanDecodeVideo() {
		t.Skip("no video decoder here: pictures are JPEG anyway")
	}
	win := protocol.WindowInfo{WindowID: 701, PID: 9001, AppName: "Safari", BundleID: "com.apple.Safari", Title: "首页", Bounds: protocol.Rect{Width: 1600, Height: 1000}}
	plat := brokenVideo{newFakeComputer(color.RGBA{40, 90, 160, 255}, win)}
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
	app.openWindowStreamWithMode(win, ConvertColumnSlice)
	if app.activeStreamCodec == "" {
		t.Fatal("video was not asked for first")
	}
	if !pump(t, tt, 10*time.Second, func() bool { return app.streamBitmap != nil && app.lastFrameW == 320 }) {
		t.Fatalf("still loading: codec %q, gave up video %v", app.activeStreamCodec, app.cantVideo)
	}
	if app.activeStreamCodec != "" || !app.cantVideo {
		t.Fatalf("codec %q, gave up video %v", app.activeStreamCodec, app.cantVideo)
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
