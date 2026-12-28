package platform

import (
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestSessionResetReopensCapture(t *testing.T) {
	ctrl := &winStreamCtrl{opts: StreamOptions{Codec: protocol.CodecH264, WindowID: protocol.DisplayStreamFlag | 1}}
	ctrl.SetDisplayFit(390, 844, true)
	ctrl.Update(StreamOptions{MaxFPS: 30})
	line := &videoLine{jobs: make(chan videoJob), done: make(chan struct{})}
	go func() {
		<-line.jobs
		ctrl.wantKey.Store(false)
		close(line.done)
	}()
	// At the time of the switch the old video encoder may have fallen back to JPEG.
	s := winStream{ctrl: ctrl, line: line, still: winSettle, lastSum: 1, lastSent: time.Now(),
		view: screenView{retryAt: time.Now().Add(time.Second), fails: 4}}
	s.reset()
	if s.line != nil || !s.video || !ctrl.wantKey.Load() || s.still != 0 || s.lastSum != 0 || !s.lastSent.IsZero() || !s.view.retryAt.IsZero() {
		t.Fatal("old picture, encoder or DXGI backoff survived the session switch")
	}
	if o := ctrl.get(); o.FitWidth != 390 || o.FitHeight != 844 || !o.FitExact {
		t.Fatal("lost the phone's latest shape during capture restart")
	}
}
