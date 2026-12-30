package platform

import (
	"bytes"
	"context"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"anyremote/internal/protocol"
)

func onCOMThread() {
	_, _ = NewProvider()   // for real pixels on a scaled display
	runtime.LockOSThread() // for good: COM stays on it
	const multithreaded = 0
	pCoInitializeEx.Call(0, multithreaded)
}

// testCard is a real graphics card's device, or one on the processor.
func testCard(t *testing.T, real bool) *d3dCard {
	c := &d3dCard{}
	t.Cleanup(c.close)
	var adapter uintptr
	if real {
		var factory uintptr
		if hr, _, _ := pCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory))); comFailed(hr) {
			t.Skip("no DXGI here")
		}
		defer comFree(&factory)
		comCall(factory, factoryEnumAdapters1, 0, uintptr(unsafe.Pointer(&adapter)))
		defer comFree(&adapter)
	}
	if err := c.open(adapter); err != nil {
		t.Skipf("no Direct3D here: %v", err)
	}
	return c
}

func furthest(a, b []byte) (most int) {
	for i := range a {
		most = max(most, int(a[i])-int(b[i]), int(b[i])-int(a[i]))
	}
	return most
}

// The card makes of a picture what the processor does.
func TestCardPictures(t *testing.T) {
	onCOMThread()
	c := testCard(t, false)
	const w, h = 1000, 600
	pix := textScreen(w, h, 3)
	r := rand.New(rand.NewPCG(1, 2))
	for y := 300; y < 500; y++ { // the worst there is
		for x := 100; x < 700; x++ {
			v := r.Uint32()
			copy(pix[(y*w+x)*4:], []byte{byte(v), byte(v >> 8), byte(v >> 16), 0})
		}
	}
	var src d3dTexture
	defer src.free()
	if err := c.texture(&src, w, h, dxgiBGRA8, d3dBindShader); err != nil {
		t.Fatal(err)
	}
	c.upload(&src, pix)
	var m nv12Maker
	defer m.close()
	all := fitRect{0, 0, w, h}
	for _, k := range []struct {
		from, seen fitRect
		dw, dh     int
	}{
		{all, all, w, h}, {all, all, 750, 450}, {all, all, 640, 384}, {all, all, 300, 180},
		{fitRect{101, 51, 601, 401}, all, 600, 400},                    // a part, made even
		{fitRect{-8, -8, 616, 416}, fitRect{0, 0, 600, 400}, 616, 416}, // a maximized window
	} {
		got, err := m.picture(c, &src, k.from, k.seen, k.dw, k.dh, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		part := make([]byte, k.from.w*k.from.h*4)
		for y := range k.from.h {
			for x := range k.from.w {
				sx, sy := k.from.x+x, k.from.y+y
				if k.seen.contains(fitRect{sx, sy, 1, 1}) {
					copy(part[(y*k.from.w+x)*4:], pix[(sy*w+sx)*4:(sy*w+sx)*4+4])
				}
			}
		}
		want := make([]byte, k.dw*k.dh*3/2)
		px, stride, lay := scaledPixels(part, k.from.w, k.from.h, winLayout, k.dw, k.dh)
		toNV12(want, k.dw, px, stride, k.dw, k.dh, lay)
		if off := furthest(got, want); off > 3 {
			t.Errorf("%v seen %v at %d×%d: off by %d", k.from, k.seen, k.dw, k.dh, off)
		}
	}
}

// A turned display gives its pictures as they were before the turn: they come out the right way up.
func TestCardTurnsPictures(t *testing.T) {
	onCOMThread()
	c := testCard(t, false)
	const w, h = 600, 1000 // as it is seen upright
	pix := textScreen(w, h, 3)
	var m nv12Maker
	defer m.close()
	for turn := range 4 {
		tw, th := w, h
		if turn&1 != 0 {
			tw, th = h, w
		}
		given := make([]byte, w*h*4)
		for y := range h {
			for x := range w {
				gx, gy := x, y
				switch turn { // clockwise by a quarter: the top left corner was at the bottom left
				case 1:
					gx, gy = y, w-1-x
				case 2:
					gx, gy = w-1-x, h-1-y
				case 3:
					gx, gy = h-1-y, x
				}
				copy(given[(gy*tw+gx)*4:], pix[(y*w+x)*4:(y*w+x)*4+4])
			}
		}
		src := d3dTexture{turn: turn}
		if err := c.texture(&src, tw, th, dxgiBGRA8, d3dBindShader); err != nil {
			t.Fatal(err)
		}
		c.upload(&src, given)
		all := fitRect{0, 0, w, h}
		got, err := m.picture(c, &src, all, all, 300, 500, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := make([]byte, 300*500*3/2)
		px, stride, lay := scaledPixels(pix, w, h, winLayout, 300, 500)
		toNV12(want, 300, px, stride, 300, 500, lay)
		if off := furthest(got, want); off > 3 {
			t.Errorf("turned %d times: off by %d", turn, off)
		}
		src.free()
	}
}

// The display's pictures come from the card, and are what a screenshot shows.
func TestScreenView(t *testing.T) {
	onCOMThread()
	var v screenView
	defer v.close()
	x, y, w, h, err := targetRect(0)
	if err != nil || w <= 0 {
		t.Skip("no display here")
	}
	var got []byte
	var dw, dh int
	for until := time.Now().Add(5 * time.Second); got == nil; time.Sleep(20 * time.Millisecond) {
		if pic, pw, ph, _, ok := v.nv12(0, winVideoLimits{}, false, 20*time.Millisecond); ok {
			got, dw, dh = bytes.Clone(pic), pw, ph
		} else if time.Now().After(until) {
			t.Skipf("the card gives no picture of the display here: %s", v.lastErr)
		}
	}
	if v.tap.card.dev == 0 || slices.Max(got) == slices.Min(got) {
		t.Fatal("an empty picture")
	}
	pix, err := grab(0, x, y, w, h, false)
	if err != nil {
		t.Skip(err)
	}
	want := make([]byte, dw*dh*3/2)
	px, stride, lay := scaledPixels(pix, w, h, winLayout, dw, dh)
	toNV12(want, dw, px, stride, dw, dh, lay)
	off := 0
	for i := range got {
		if d := int(got[i]) - int(want[i]); d > 4 || d < -4 {
			off++
		}
	}
	t.Logf("%d×%d: %d of %d values differ", dw, dh, off, len(got))
	if off > len(got)/20 { // something may have moved
		t.Errorf("not what the screen shows")
	}

	// A second stream of the same display, as Windows gives only one.
	var v2 screenView
	defer v2.close()
	if v2.tap, err = useTap(fitRect{x, y, w, h}); err != nil || v2.tap != v.tap {
		t.Fatalf("a second look at the display: %v", err)
	}
}

func middle(d []time.Duration) time.Duration {
	slices.Sort(d)
	return d[len(d)/2].Round(100 * time.Microsecond)
}

// How long a 4K picture takes, the old way and by the card.
func TestSpeedOf4K(t *testing.T) {
	if os.Getenv("ANYREMOTE_SPEED") == "" {
		t.Skip("set ANYREMOTE_SPEED")
	}
	onCOMThread()
	if err := mfStart(); err != nil {
		t.Skip(err)
	}
	const w, h = 3840, 2160
	screens := [][]byte{textScreen(w, h, 1), textScreen(w, h, 2), textScreen(w, h, 3)}
	c := testCard(t, os.Getenv("ANYREMOTE_SPEED") != "warp")
	var src d3dTexture
	defer src.free()
	if err := c.texture(&src, w, h, dxgiBGRA8, d3dBindShader); err != nil {
		t.Fatal(err)
	}
	var m nv12Maker
	defer m.close()
	for _, dw := range []int{3840, 2880, 1920} {
		dh := dw * 9 / 16 &^ 1
		var old, card []time.Duration
		nv := make([]byte, dw*dh*3/2)
		for i := range 12 {
			at := time.Now()
			px, stride, lay := scaledPixels(screens[i%3], w, h, winLayout, dw, dh)
			toNV12(nv, dw, px, stride, dw, dh, lay)
			old = append(old, time.Since(at))
			c.upload(&src, screens[i%3])
			at = time.Now()
			if _, err := m.picture(c, &src, fitRect{0, 0, w, h}, fitRect{0, 0, w, h}, dw, dh, 0, 0, 0); err != nil {
				t.Fatal(err)
			}
			card = append(card, time.Since(at))
		}
		t.Logf("%d wide, ready to encode: %v by the processor, %v by the card", dw, middle(old), middle(card))
		for _, onCard := range []bool{false, true} {
			e, err := newWinEncoder(dw, dh, videoBitrate(dw, dh, 84, 60, false), 60, onCard)
			if err != nil {
				t.Fatal(err)
			}
			if e.onCard() == onCard {
				var took []time.Duration
				for i := range 40 {
					at := time.Now()
					if _, _, err := e.encodeNV12(func(dst []byte) { toNV12(dst, dw, screens[i%3], w*4, dw, dh, winLayout) }, false); err != nil {
						t.Errorf("on the card %v: %v", onCard, err)
						break
					}
					took = append(took, time.Since(at))
				}
				if len(took) > 0 {
					t.Logf("%d wide, encoding with NV12 made: %v, on the card %v", dw, middle(took), onCard)
				}
			}
			e.close()
		}
	}
	x, y, sw, sh, err := targetRect(0)
	if err != nil {
		return
	}
	var grabs []time.Duration
	for range 12 {
		at := time.Now()
		if _, err := grab(0, x, y, sw, sh, false); err != nil {
			return
		}
		grabs = append(grabs, time.Since(at))
	}
	t.Logf("a screenshot of this display (%d×%d): %v", sw, sh, middle(grabs))
}

// A stream of the display, as a phone gets it.
func TestDesktopStream(t *testing.T) {
	p, _ := NewProvider()
	ctx, cancel := context.WithCancel(context.Background())
	frames := make(chan CapturedFrame, 1000)
	ctrl, err := p.StartWindowStream(ctx, StreamOptions{WindowID: winDisplayID, MaxFPS: 60, MaxWidth: 2880, Quality: 84, Codec: protocol.CodecHEVC}, func(cf CapturedFrame) { frames <- cf })
	if err != nil {
		cancel()
		t.Skip(err)
	}
	at := time.Now()
	next := func() CapturedFrame {
		select {
		case cf := <-frames:
			return cf
		case <-time.After(15 * time.Second):
			t.Fatal("no picture")
			panic("")
		}
	}
	cf := next()
	if cf.Codec != protocol.CodecH264 || !cf.Keyframe {
		t.Fatalf("the first picture: codec %d, keyframe %v", cf.Codec, cf.Keyframe)
	}
	if t.Logf("made by %+v", cf.Made); cf.Made.Capture == "" || cf.Made.Encoder == "" || !cf.Made.OnCard && cf.Made.Encoder != "Microsoft" {
		t.Errorf("made by %+v", cf.Made)
	}
	t.Logf("the first picture after %v", time.Since(at).Round(time.Millisecond))
	ctrl.(KeyframeRequester).RequestKeyframe()
	for n := 1; !next().Keyframe; n++ {
		if n > 30 {
			t.Fatal("no keyframe when asked for one")
		}
	}
	cancel()
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
		taps.mu.Lock()
		left := len(taps.list)
		taps.mu.Unlock()
		if left == 0 {
			return
		}
	}
	t.Error("the display is still watched after the stream")
}

func TestRefreshRate(t *testing.T) {
	onCOMThread()
	for _, m := range rawMonitors() {
		w, h, hz, ok := displayMode(m.devName, -1)
		if !ok || w != int(m.rect.Right-m.rect.Left) || h != int(m.rect.Bottom-m.rect.Top) {
			t.Errorf("%s: %d×%d at %d Hz, %v; it is %v", m.devName, w, h, hz, ok, m.rect)
		}
		best := map[[2]int]int{}
		for n := 0; ; n++ {
			w, h, hz, ok := displayMode(m.devName, n)
			if !ok {
				break
			}
			best[[2]int{w, h}] = max(best[[2]int{w, h}], hz)
		}
		t.Logf("%s: %d×%d at %d Hz; fastest at each size: %v", m.devName, w, h, hz, best)
	}
	if hz := refreshRate(0); hz < 20 || hz > 1000 {
		t.Errorf("the desktop refreshes at %d Hz", hz)
	}
}

func TestStreamPace(t *testing.T) {
	now := time.Now()
	for _, c := range []struct {
		ask, hz int
		card    bool
		want    int
	}{{30, 144, true, 30}, {144, 144, false, 60}, {144, 60, true, 60}, {144, 59, true, 60}, {144, 120, true, 120}, {144, 240, true, 144}, {120, 144, true, 120}} {
		s := winStream{line: &videoLine{}, hz: c.hz, hzAt: now.Add(time.Hour)}
		s.line.onCard.Store(c.card)
		if got := s.pace(normalizeStream(StreamOptions{MaxFPS: c.ask})); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
}

// While a picture is encoded the next one is taken: neither may write over the other, and they come
// out in order.
func TestVideoLineOrder(t *testing.T) {
	onCOMThread()
	if err := mfStart(); err != nil {
		t.Skip(err)
	}
	const w, h = 1280, 720
	c := testCard(t, false)
	var src d3dTexture
	defer src.free()
	if err := c.texture(&src, w, h, dxgiBGRA8, d3dBindShader); err != nil {
		t.Fatal(err)
	}
	var m nv12Maker
	defer m.close()
	var got []uint64
	done := make(chan struct{})
	const n = 60
	l := newVideoLine(&winStreamCtrl{}, func(cf CapturedFrame) {
		if got = append(got, cf.TimestampUs); cf.TimestampUs == n-1 {
			close(done)
		}
	})
	defer close(l.jobs)
	o := normalizeStream(StreamOptions{MaxFPS: 60, MaxWidth: w, Quality: 84})
	grey := make([]byte, w*h*4)
	var torn atomic.Int32
	for i := range n {
		for k := range grey {
			grey[k] = byte(i * 4)
		}
		c.upload(&src, grey)
		all := fitRect{0, 0, w, h}
		nv, err := m.picture(c, &src, all, all, w, h, 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		want := nv[0]
		l.jobs <- videoJob{o: o, at: uint64(i), fromCard: true, pic: nv12Picture{w, h, func(dst []byte) {
			time.Sleep(3 * time.Millisecond) // long enough for the next to be made
			copy(dst, nv)
			for _, v := range dst[:w*h] {
				if v != want {
					torn.Add(1)
					break
				}
			}
		}}}
		m.lent = true
	}
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the last picture never came")
	}
	if x := torn.Load(); x > 0 {
		t.Errorf("%d pictures were written over while they were encoded", x)
	}
	if !slices.IsSorted(got) || len(got) != n {
		t.Errorf("%d of %d pictures, in this order: %v", len(got), n, got)
	}
}

// A rejected tall picture retries at the previous height, even on an idle
// desktop. A second picture may have been captured before the rejection.
func TestVideoLineTallRetry(t *testing.T) {
	ctrl := &winStreamCtrl{}
	line := newVideoLine(ctrl, func(CapturedFrame) { t.Error("unexpected frame") })
	line.noCard = true // no GPU needed to exercise the size check
	o := normalizeStream(StreamOptions{MaxWidth: 1200, MaxFPS: 60})
	// An odd side makes rejection deterministic, even on a tall-capable encoder.
	line.jobs <- videoJob{o: o, pic: nv12Picture{w: 1200, h: 2601}}
	line.jobs <- videoJob{o: o, pic: nv12Picture{w: 1200, h: 2600, fill: func([]byte) {
		t.Error("encoded the stale tall picture")
	}}}
	close(line.jobs)
	<-line.done
	if line.failed.Load() || !line.limitHeight.Load() || !ctrl.wantKey.Load() {
		t.Fatalf("failed=%v, limitHeight=%v, wantKey=%v", line.failed.Load(), line.limitHeight.Load(), ctrl.wantKey.Load())
	}
}
