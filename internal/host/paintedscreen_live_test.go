package host_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"sync"
	"testing"
	"time"

	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// paintedScreen is a computer with nothing but a drawing on its screen, made as large as a phone asks:
// a menu bar, a Dock, a line of one pixel around it, and stripes one pixel wide, which show gray
// wherever the phone scales the picture. It moves no real window or screen.
type paintedScreen struct {
	iconProvider
	t *testing.T
}

func (p *paintedScreen) Permissions() platform.PermissionStatus {
	return platform.PermissionStatus{ScreenRecording: true, Accessibility: true}
}

func (p *paintedScreen) ListDisplays() ([]protocol.DisplayInfo, error) {
	return []protocol.DisplayInfo{{DisplayID: protocol.DisplayStreamFlag | 1, Name: "画", Main: true, Bounds: protocol.Rect{Width: 1920, Height: 1080}},
		{DisplayID: protocol.DisplayStreamFlag | 2, Name: "画二", Bounds: protocol.Rect{X: 1920, Width: 1920, Height: 1080}}}, nil
}

type paintedCtrl struct {
	mu   sync.Mutex
	opts platform.StreamOptions
	p    *paintedScreen
}

func (c *paintedCtrl) set(f func(*platform.StreamOptions)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	was := c.opts
	f(&c.opts)
	if was.FitWidth != c.opts.FitWidth || was.FitHeight != c.opts.FitHeight || was.MaxWidth != c.opts.MaxWidth {
		c.p.t.Logf("asked for %d×%d (exact %v), at most %d pixels wide", c.opts.FitWidth, c.opts.FitHeight, c.opts.FitExact, c.opts.MaxWidth)
	}
}

func (c *paintedCtrl) Update(o platform.StreamOptions) {
	c.set(func(now *platform.StreamOptions) { now.MaxWidth, now.Quality = o.MaxWidth, o.Quality })
}
func (c *paintedCtrl) SetDisplayFit(w, h int, exact bool) {
	c.set(func(now *platform.StreamOptions) { now.FitWidth, now.FitHeight, now.FitExact = w, h, exact })
}

func (c *paintedCtrl) picture() (*image.RGBA, int, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	w, h := 1920, 1080
	if c.opts.FitWidth > 0 {
		w, h = platform.FitScreenSize(c.opts.FitWidth, c.opts.FitHeight, c.opts.FitExact)
	}
	w, h = w*2, h*2
	if m := c.opts.MaxWidth; m > 0 && w > m {
		w, h = m&^1, (h*m/w)&^1
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill := func(r image.Rectangle, c color.RGBA) {
		draw.Draw(img, r, &image.Uniform{C: c}, image.Point{}, draw.Src)
	}
	wall := color.RGBA{40, 90, 140, 255}
	if c.opts.WindowID == protocol.DisplayStreamFlag|2 {
		wall = color.RGBA{150, 60, 60, 255}
	}
	fill(img.Bounds(), wall)
	fill(image.Rect(0, 0, w, 60), color.RGBA{230, 230, 230, 255})              // the menu bar
	fill(image.Rect(w/8, h-140, w*7/8, h-20), color.RGBA{240, 200, 90, 255})   // the Dock
	fill(image.Rect(60, 160, w-60, h-170), color.RGBA{250, 250, 250, 255})     // a window
	fill(image.Rect(100, h-260, w-100, h-200), color.RGBA{120, 200, 120, 255}) // its text box
	for x := 100; x < w-100; x += 2 {                                          // the stripes
		fill(image.Rect(x, 300, x+1, 500), color.RGBA{0, 0, 0, 255})
	}
	for y := 600; y < 800; y += 2 {
		fill(image.Rect(100, y, w-100, y+1), color.RGBA{0, 0, 0, 255})
	}
	red := color.RGBA{255, 0, 0, 255}
	for _, r := range []image.Rectangle{image.Rect(0, 0, w, 4), image.Rect(0, h-4, w, h), image.Rect(0, 0, 4, h), image.Rect(w-4, 0, w, h)} {
		fill(r, red)
	}
	return img, w, h
}

func (p *paintedScreen) StartWindowStream(ctx context.Context, opts platform.StreamOptions, f func(platform.CapturedFrame)) (platform.StreamController, error) {
	c := &paintedCtrl{p: p}
	c.set(func(now *platform.StreamOptions) { *now = opts })
	go func() {
		time.Sleep(1200 * time.Millisecond) // long enough to see what a switch shows meanwhile
		for seq := uint64(1); ctx.Err() == nil; seq++ {
			img, w, h := c.picture()
			var b bytes.Buffer
			_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 100})
			f(platform.CapturedFrame{Seq: seq, WindowID: opts.WindowID, Width: uint32(w), Height: uint32(h), TimestampUs: uint64(time.Now().UnixMicro()), Codec: protocol.CodecJPEG, Data: b.Bytes()})
			time.Sleep(300 * time.Millisecond)
		}
	}()
	return c, nil
}

// TestPaintedScreenHost runs such a computer, for looking at how a phone lays its picture out:
// ANYREMOTE_PAINTED_SCREEN=<config dir> go test -v -run PaintedScreenHost -timeout 0 ./internal/host
func TestPaintedScreenHost(t *testing.T) {
	dir := os.Getenv("ANYREMOTE_PAINTED_SCREEN")
	if dir == "" {
		t.Skip("set ANYREMOTE_PAINTED_SCREEN")
	}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:7899", ConfigDir: dir, FixedPIN: "135792", Platform: &paintedScreen{t: t}})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	time.Sleep(20 * time.Minute)
}
