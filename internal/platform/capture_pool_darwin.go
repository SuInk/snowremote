//go:build darwin && !ios

package platform

import (
	"context"
	"log"
	"sync"

	"anyremote/internal/protocol"
)

// One pool per provider. Serialize starts and changes for the same source,
// without keeping other windows or the frame delivery path waiting for macOS.
type capturePool struct {
	mu      sync.Mutex
	windows map[uint32]*captureWindow
}

type nativeCapture interface {
	StreamController
	KeyframeRequester
	DisplayFitter
	CaptureWaiter
}
type captureStart func(context.Context, StreamOptions, func(CapturedFrame)) (nativeCapture, error)

type captureWindow struct {
	refs   int // under pool.mu
	mu     sync.Mutex
	start  captureStart
	groups map[StreamOptions]*captureGroup
}

type captureGroup struct {
	ctrl   nativeCapture
	cancel context.CancelCauseFunc

	mu      sync.Mutex                  // frame delivery only; never call a viewer under this lock
	viewers map[*captureViewer]struct{} // membership changes take both window.mu and group.mu
	jpeg    CapturedFrame
}

type captureViewer struct {
	window  *captureWindow
	opts    StreamOptions
	group   *captureGroup
	waiting bool // under group.mu, until a decodable keyframe
	frames  chan CapturedFrame
	done    chan struct{}
}

func (p *capturePool) join(ctx context.Context, opts StreamOptions, send func(CapturedFrame), start captureStart) (StreamController, error) {
	p.mu.Lock()
	if p.windows == nil {
		p.windows = make(map[uint32]*captureWindow)
	}
	w := p.windows[opts.WindowID]
	if w == nil {
		w = &captureWindow{start: start, groups: make(map[StreamOptions]*captureGroup)}
		p.windows[opts.WindowID] = w
	}
	w.refs++
	p.mu.Unlock()
	release := func() {
		p.mu.Lock()
		w.refs--
		if w.refs == 0 {
			delete(p.windows, opts.WindowID)
		}
		p.mu.Unlock()
	}
	v := &captureViewer{window: w, frames: make(chan CapturedFrame, 4), done: make(chan struct{})}
	w.mu.Lock()
	err := ctx.Err()
	if err == nil {
		err = v.change(opts)
	}
	w.mu.Unlock()
	if err != nil {
		release()
		return nil, err
	}
	go func() {
		defer close(v.done)
		defer release()
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
			case frame := <-v.frames:
				if ctx.Err() == nil {
					send(frame)
				}
			}
		}
		w.mu.Lock()
		v.detach(context.Cause(ctx))
		w.mu.Unlock()
	}()
	return v, nil
}

// change runs under window.mu. Start a replacement before detaching so a
// failed parameter split leaves the existing picture intact.
func (v *captureViewer) change(o StreamOptions) error {
	w := v.window
	if o.MaxFPS <= 0 {
		o.MaxFPS = 60
	}
	if o.MaxWidth <= 0 {
		o.MaxWidth = 2200
	}
	if o.Quality <= 0 {
		o.Quality = 80
	}
	if v.group != nil && o == v.opts {
		return nil
	}
	g := w.groups[o]
	if g == nil && v.group != nil && len(v.group.viewers) == 1 {
		// A single viewer can keep the encoder and its reference pictures.
		g = v.group
		delete(w.groups, v.opts)
		if o.FitWidth != v.opts.FitWidth || o.FitHeight != v.opts.FitHeight || o.FitExact != v.opts.FitExact {
			g.ctrl.SetDisplayFit(o.FitWidth, o.FitHeight, o.FitExact)
		}
		g.ctrl.Update(o)
		w.groups[o] = g
		v.opts = o
		return nil
	}
	fresh := g == nil
	if fresh {
		ctx, cancel := context.WithCancelCause(context.Background())
		g = &captureGroup{cancel: cancel, viewers: make(map[*captureViewer]struct{})}
		// The native poller can publish its first frame before start returns.
		g.mu.Lock()
		ctrl, err := w.start(ctx, o, g.publish)
		if err != nil {
			g.mu.Unlock()
			cancel(err)
			return err
		}
		g.ctrl = ctrl
		w.groups[o] = g
	}
	if v.group != nil {
		v.detach(nil)
	}
	if !fresh {
		g.mu.Lock()
	}
	v.group, v.opts = g, o
	video := protocol.IsVideo(o.Codec) || o.Codec == protocol.CodecHEVC444
	v.waiting = video
	g.viewers[v] = struct{}{}
	if !video && g.jpeg.Data != nil {
		v.frames <- g.jpeg
	}
	g.mu.Unlock()
	if video && !fresh {
		g.ctrl.RequestKeyframe()
	}
	return nil
}

func (v *captureViewer) detach(cause error) {
	g := v.group
	g.mu.Lock()
	delete(g.viewers, v)
	last := len(g.viewers) == 0
	g.mu.Unlock()
	v.group = nil
	v.discardFrames()
	if last {
		delete(v.window.groups, v.opts)
		g.cancel(cause)
		<-g.ctrl.CaptureDone()
	}
}

// No sender can enqueue while a viewer is detached or group.mu is held.
func (v *captureViewer) discardFrames() {
	for {
		select {
		case <-v.frames:
		default:
			return
		}
	}
}

// Payloads are immutable. Overflow is per viewer: discard that viewer's
// broken prediction chain and resume at a keyframe, never block other links.
func (g *captureGroup) publish(f CapturedFrame) {
	video := protocol.IsVideo(f.Codec)
	g.mu.Lock()
	if !video {
		g.jpeg = f
	}
	request := false
	for v := range g.viewers {
		if v.waiting && !f.Keyframe {
			continue
		}
		select {
		case v.frames <- f:
		default:
			v.discardFrames()
			if video && !f.Keyframe {
				v.waiting = true
				request = true
				continue
			}
			v.frames <- f
		}
		v.waiting = false
	}
	g.mu.Unlock()
	if request {
		g.ctrl.RequestKeyframe()
	}
}

func (v *captureViewer) CaptureDone() <-chan struct{} { return v.done }
func (v *captureViewer) RequestKeyframe() {
	v.window.mu.Lock()
	defer v.window.mu.Unlock()
	if v.group != nil {
		v.group.ctrl.RequestKeyframe()
	}
}
func (v *captureViewer) Update(o StreamOptions) {
	v.window.mu.Lock()
	defer v.window.mu.Unlock()
	if v.group == nil {
		return
	}
	// Host bitrate updates omit codec, window and virtual display settings.
	next := v.opts
	next.MaxFPS, next.MaxWidth, next.Quality = o.MaxFPS, o.MaxWidth, o.Quality
	next.ShowCursor, next.Boost = o.ShowCursor, o.Boost
	if err := v.change(next); err != nil {
		log.Printf("capture settings unchanged: %v", err)
	}
}
func (v *captureViewer) SetDisplayFit(width, height int, exact bool) {
	v.window.mu.Lock()
	defer v.window.mu.Unlock()
	if v.group == nil || v.opts.FitWidth <= 0 || width <= 0 || height <= 0 {
		return
	}
	next := v.opts
	next.FitWidth, next.FitHeight, next.FitExact = width, height, exact
	if err := v.change(next); err != nil {
		log.Printf("capture shape unchanged: %v", err)
	}
}
