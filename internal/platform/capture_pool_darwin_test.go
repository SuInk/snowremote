//go:build darwin && !ios

package platform

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

type fakeCapture struct {
	ctx     context.Context
	publish func(CapturedFrame)
	keys    atomic.Int32
	updates atomic.Int32
}

func (f *fakeCapture) CaptureDone() <-chan struct{} { return f.ctx.Done() }
func (f *fakeCapture) RequestKeyframe()             { f.keys.Add(1) }
func (f *fakeCapture) SetDisplayFit(int, int, bool) {}
func (f *fakeCapture) Update(StreamOptions)         { f.updates.Add(1) }

func waitCapture[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case x := <-ch:
		return x
	case <-time.After(2 * time.Second):
		t.Fatal("capture timed out")
		panic("unreachable")
	}
}

func TestCapturePoolSplitAndRejoin(t *testing.T) {
	var p capturePool
	var sources []*fakeCapture
	start := func(ctx context.Context, o StreamOptions, publish func(CapturedFrame)) (nativeCapture, error) {
		if o.MaxWidth == 999 {
			return nil, errors.New("unavailable")
		}
		f := &fakeCapture{ctx: ctx, publish: publish}
		sources = append(sources, f)
		return f, nil
	}
	opts := StreamOptions{WindowID: 7, Codec: protocol.CodecH264, MaxWidth: 1280, MaxFPS: 30, Quality: 80}
	join := func(o StreamOptions) (*captureViewer, chan CapturedFrame, context.CancelCauseFunc) {
		ctx, cancel := context.WithCancelCause(t.Context())
		got := make(chan CapturedFrame, 10)
		ctrl, err := p.join(ctx, o, func(f CapturedFrame) { got <- f }, start)
		if err != nil {
			t.Fatal(err)
		}
		return ctrl.(*captureViewer), got, cancel
	}
	a, first, stopA := join(opts)
	frame := func(seq uint64, key bool) CapturedFrame {
		return CapturedFrame{Seq: seq, Keyframe: key, Codec: opts.Codec, Data: []byte{7}}
	}
	src := sources[0]
	src.publish(frame(1, true))
	waitCapture(t, first)
	b, second, stopB := join(opts)
	if len(sources) != 1 || src.keys.Load() != 1 {
		t.Fatal("expected one source and a keyframe request")
	}
	src.publish(frame(2, false))
	key := frame(3, true)
	src.publish(key)
	if waitCapture(t, first).Seq != 2 || waitCapture(t, first).Seq != 3 {
		t.Fatal("first stream interrupted")
	}
	if f := waitCapture(t, second); f.Seq != 3 || &f.Data[0] != &key.Data[0] {
		t.Fatal("expected shared keyframe")
	}
	b.Update(StreamOptions{MaxWidth: 999})
	if a.group != b.group {
		t.Fatal("failed split lost the existing source")
	}
	b.Update(StreamOptions{MaxWidth: 800})
	if len(sources) != 2 || src.updates.Load() != 0 || b.opts.Codec != opts.Codec || b.opts.WindowID != opts.WindowID {
		t.Fatal("split changed original source or lost codec")
	}
	b.Update(opts)
	if a.group != b.group || sources[1].ctx.Err() == nil {
		t.Fatal("identical streams did not rejoin")
	}
	stopA(ErrViewerStopped)
	waitCapture(t, a.CaptureDone())
	if src.ctx.Err() != nil {
		t.Fatal("stopping first viewer stopped everyone")
	}
	src.publish(frame(4, true))
	if waitCapture(t, second).Seq != 4 {
		t.Fatal("second lost frames")
	}
	b.Update(StreamOptions{MaxWidth: 1000})
	if src.updates.Load() != 1 || len(sources) != 2 {
		t.Fatal("sole viewer should update in place")
	}
	stopB(ErrViewerStopped)
	waitCapture(t, b.CaptureDone())
	if context.Cause(src.ctx) != ErrViewerStopped || len(p.windows) != 0 {
		t.Fatal("final stop did not release capture")
	}
}

func TestCapturePoolConcurrent(t *testing.T) {
	var p capturePool
	var starts atomic.Int32
	start := func(ctx context.Context, o StreamOptions, send func(CapturedFrame)) (nativeCapture, error) {
		starts.Add(1)
		return &fakeCapture{ctx: ctx, publish: send}, nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var wg sync.WaitGroup
	viewers := make([]*captureViewer, 16)
	for i := range viewers {
		wg.Go(func() {
			opts := StreamOptions{WindowID: 1, Codec: protocol.CodecHEVC, ShowCursor: i%2 == 1}
			ctrl, err := p.join(ctx, opts, func(CapturedFrame) {}, start)
			if err != nil {
				t.Error(err)
				return
			}
			viewers[i] = ctrl.(*captureViewer)
		})
	}
	wg.Wait()
	if starts.Load() != 2 {
		t.Fatalf("got %d sources, want two cursor settings", starts.Load())
	}
	cancel()
	for _, v := range viewers {
		waitCapture(t, v.done)
	}
	if len(p.windows) != 0 {
		t.Fatal("leaked window")
	}
}

func TestCaptureSlowViewer(t *testing.T) {
	src := &fakeCapture{}
	slow := &captureViewer{frames: make(chan CapturedFrame, 1)}
	fast := &captureViewer{frames: make(chan CapturedFrame, 4)}
	g := &captureGroup{ctrl: src, viewers: map[*captureViewer]struct{}{slow: {}, fast: {}}}
	for i := uint64(1); i <= 4; i++ {
		g.publish(CapturedFrame{Codec: protocol.CodecH264, Seq: i, Keyframe: i == 1 || i == 4})
	}
	if src.keys.Load() != 1 || waitCapture(t, slow.frames).Seq != 4 {
		t.Fatal("slow viewer did not recover at next keyframe")
	}
	for i := uint64(1); i <= 4; i++ {
		if waitCapture(t, fast.frames).Seq != i {
			t.Fatal("slow viewer disrupted healthy viewer")
		}
	}
}
