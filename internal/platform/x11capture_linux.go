//go:build linux && !android

package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"image/jpeg"
	"log"
	"sync"
	"time"

	"github.com/jezek/xgb/shm"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
	"golang.org/x/sys/unix"

	"anyremote/internal/protocol"
)

// x11Grabber takes pictures of a part of the screen: through a shared memory segment (MIT-SHM) when
// the X server is on this machine, else over the connection (GetImage).
type x11Grabber struct {
	s      *x11Session
	useShm bool
	seg    shm.Seg
	shmID  int
	mem    []byte
	canvas []byte // a window partly off the screen: its picture, the off part black
}

func (s *x11Session) newGrabber() *x11Grabber {
	return &x11Grabber{s: s, useShm: s.hasShm}
}

func (g *x11Grabber) close() {
	if g.mem != nil {
		shm.Detach(g.s.c, g.seg)
		_ = unix.SysvShmDetach(g.mem)
		g.mem = nil
	}
}

// ensureShm makes the shared segment at least size bytes.
func (g *x11Grabber) ensureShm(size int) error {
	if g.mem != nil && len(g.mem) >= size {
		return nil
	}
	g.close()
	// Room for the whole screen, so a window that grows doesn't need a new one.
	size = max(size, g.s.width*g.s.height*4)
	id, err := unix.SysvShmGet(unix.IPC_PRIVATE, size, unix.IPC_CREAT|0o600)
	if err != nil {
		return err
	}
	mem, err := unix.SysvShmAttach(id, 0, 0)
	if err != nil {
		_, _ = unix.SysvShmCtl(id, unix.IPC_RMID, nil)
		return err
	}
	seg, err := shm.NewSegId(g.s.c)
	if err == nil {
		err = shm.AttachChecked(g.s.c, seg, uint32(id), false).Check()
	}
	// Marked for removal now: it goes when both sides have let go of it.
	_, _ = unix.SysvShmCtl(id, unix.IPC_RMID, nil)
	if err != nil {
		_ = unix.SysvShmDetach(mem)
		return err
	}
	g.seg, g.shmID, g.mem = seg, id, mem
	return nil
}

// grab takes the screen's x,y,w,h (already on the screen): 32-bit pixels, w*4 bytes a row.
func (g *x11Grabber) grab(x, y, w, h int) ([]byte, error) {
	n := w * h * 4
	if g.useShm {
		err := g.ensureShm(n)
		if err == nil {
			_, err = shm.GetImage(g.s.c, xproto.Drawable(g.s.root), int16(x), int16(y), uint16(w), uint16(h),
				0xffffffff, xproto.ImageFormatZPixmap, g.seg, 0).Reply()
		}
		if err == nil {
			return g.mem[:n], nil
		}
		log.Printf("Linux 图形: XShm 截图不可用（%v），改用 GetImage", err)
		g.close()
		g.useShm = false
	}
	r, err := xproto.GetImage(g.s.c, xproto.ImageFormatZPixmap, xproto.Drawable(g.s.root),
		int16(x), int16(y), uint16(w), uint16(h), 0xffffffff).Reply()
	if err != nil {
		return nil, err
	}
	if len(r.Data) < n {
		return nil, fmt.Errorf("截图数据不完整（%d < %d 字节）", len(r.Data), n)
	}
	return r.Data[:n], nil
}

// grabRect takes the picture of a rectangle of the screen that may lie partly off it: w×h pixels,
// what is off the screen black.
func (g *x11Grabber) grabRect(x, y, w, h int) ([]byte, error) {
	cx, cy, cw, ch := intersect(x, y, w, h, g.s.width, g.s.height)
	if cw == 0 {
		return nil, errors.New("窗口不在屏幕上")
	}
	pix, err := g.grab(cx, cy, cw, ch)
	if err != nil {
		return nil, err
	}
	if cx == x && cy == y && cw == w && ch == h {
		return pix, nil
	}
	n := w * h * 4
	if cap(g.canvas) < n {
		g.canvas = make([]byte, n)
	}
	c := g.canvas[:n]
	clear(c)
	for row := 0; row < ch; row++ {
		dst := ((cy-y+row)*w + (cx - x)) * 4
		copy(c[dst:dst+cw*4], pix[row*cw*4:(row+1)*cw*4])
	}
	return c, nil
}

// drawPointer lays the mouse pointer over a picture of the screen's x,y,w,h.
func (s *x11Session) drawPointer(pix []byte, x, y, w, h int) {
	if !s.hasXFixes {
		return
	}
	c, err := xfixes.GetCursorImage(s.c).Reply()
	if err != nil {
		return
	}
	drawCursor(pix, w, h, w*4, s.lay, c.CursorImage, int(c.Width), int(c.Height),
		int(c.X)-x, int(c.Y)-y, int(c.Xhot), int(c.Yhot))
}

// PointerShape is what the mouse pointer looks like. Wayland doesn't tell.
func (p *linuxProvider) PointerShape() (protocol.PointerShape, bool) {
	if p.wl != nil {
		return protocol.PointerShape{}, false
	}
	x, err := p.session()
	if err != nil || !x.hasXFixes {
		return protocol.PointerShape{}, false
	}
	c, err := xfixes.GetCursorImage(x.c).Reply()
	if err != nil {
		return protocol.PointerShape{}, false
	}
	return p.pointer.shape(pointerFromX(c.CursorImage, int(c.Width), int(c.Height)), int(c.Xhot), int(c.Yhot), 1)
}

// shot is the picture of a window or the screen (32-bit pixels, w*4 bytes a row) and its checksum.
func (s *x11Session) shot(g *x11Grabber, id uint32, pointer bool) (pix []byte, w, h int, sum uint64, err error) {
	x, y, w, h, err := s.targetRect(id)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	pix, err = g.grabRect(x, y, w, h)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	if pointer {
		s.drawPointer(pix, x, y, w, h)
	}
	return pix, w, h, maphash.Bytes(pictureSeed, pix), nil
}

// jpegOf encodes a shot as JPEG, at most maxW wide.
func (s *x11Session) jpegOf(pix []byte, w, h, maxW, quality int) ([]byte, int, int, error) {
	dw, dh := fitWidth(w, h, maxW)
	img := scaleToRGBA(pix, w, h, w*4, s.lay, dw, dh)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: min(100, max(1, quality))}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), dw, dh, nil
}

var pictureSeed = maphash.MakeSeed()

func (p *linuxProvider) WindowThumbnail(windowID uint32, maxWidth int) ([]byte, int, int, error) {
	if maxWidth <= 0 {
		maxWidth = 480
	}
	if windowID == protocol.WallpaperStillID {
		return nil, 0, 0, errNoWallpaper // desktops keep it each their own way
	}
	if p.wl != nil {
		data, w, h, _, err := p.wl.captureJPEG(maxWidth, 70)
		return data, w, h, err
	}
	x, err := p.session()
	if err != nil {
		return nil, 0, 0, err
	}
	g := &x11Grabber{s: x} // one picture: no shared segment
	pix, w, h, _, err := x.shot(g, windowID, false)
	if err != nil {
		return nil, 0, 0, err
	}
	return x.jpegOf(pix, w, h, maxWidth, 70)
}

// x11StreamCtrl holds a stream's settings, which the client changes as it goes.
type x11StreamCtrl struct {
	mu   sync.Mutex
	opts StreamOptions
}

func normalizeX11Stream(o StreamOptions) StreamOptions {
	if o.MaxFPS <= 0 {
		o.MaxFPS = 30
	}
	o.MaxFPS = min(o.MaxFPS, 60)
	if o.MaxWidth <= 0 {
		o.MaxWidth = 1920
	}
	if o.Quality <= 0 {
		o.Quality = 75
	}
	o.Quality = min(o.Quality, 100)
	return o
}

func (c *x11StreamCtrl) Update(opts StreamOptions) {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.opts.WindowID
	c.opts = normalizeX11Stream(opts)
	c.opts.WindowID = id
}

func (c *x11StreamCtrl) get() StreamOptions {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.opts
}

// StartWindowStream sends JPEG pictures of a window, or of the whole screen, as fast as MaxFPS
// allows and only when they change (at least every 2 s). Asked for video, it sends JPEG too: the
// frames say which they are. The phone-shaped screen (FitWidth) isn't made here: the screen is
// streamed as it is.
func (p *linuxProvider) StartWindowStream(ctx context.Context, opts StreamOptions, onFrame func(CapturedFrame)) (StreamController, error) {
	if p.wl != nil {
		return p.wl.startStream(ctx, opts, onFrame)
	}
	x, err := p.session()
	if err != nil {
		return nil, err
	}
	if _, _, _, _, err := x.targetRect(opts.WindowID); err != nil {
		return nil, err
	}
	ctrl := &x11StreamCtrl{opts: normalizeX11Stream(opts)}
	g := x.newGrabber()
	go func() {
		defer g.close()
		var seq uint64
		var lastSum uint64
		var lastSent time.Time
		var lastErr string
		for {
			o := ctrl.get()
			start := time.Now()
			pix, w, h, sum, err := x.shot(g, opts.WindowID, o.ShowCursor)
			var data []byte
			if err == nil && (sum != lastSum || time.Since(lastSent) >= 2*time.Second) {
				data, w, h, err = x.jpegOf(pix, w, h, o.MaxWidth, o.Quality)
			}
			switch {
			case err != nil:
				if msg := err.Error(); msg != lastErr {
					log.Printf("Linux 图形: 窗口 %d 截图失败：%v", opts.WindowID, err)
					lastErr = msg
				}
				if x.dead.Load() {
					return
				}
			case data != nil:
				lastErr = ""
				lastSum, lastSent = sum, time.Now()
				seq++
				onFrame(CapturedFrame{
					Seq:         seq,
					WindowID:    opts.WindowID,
					Width:       uint32(w),
					Height:      uint32(h),
					TimestampUs: uint64(time.Now().UnixMicro()),
					Codec:       protocol.CodecJPEG,
					Data:        data,
				})
			}
			wait := time.Second/time.Duration(o.MaxFPS) - time.Since(start)
			if err != nil {
				wait = 500 * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(max(wait, time.Millisecond)):
			}
		}
	}()
	return ctrl, nil
}
