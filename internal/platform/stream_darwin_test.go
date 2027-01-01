//go:build darwin && !ios

package platform

import (
	"context"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestPhoneCaptureDoneAfterNativeRelease(t *testing.T) {
	stopping, release := make(chan struct{}), make(chan struct{})
	p := &darwinProvider{
		phoneScreenHz:     func(int32) {},
		streamStart3:      func(uint32, int32, int32, int32, int32, int32, int32, int32) uint64 { return 1 },
		streamPhoneScreen: func(uint64) int32 { return 1 },
		streamPollH264:    func(uint64, *uint64, *uint32, *uint32, *uint64, *int32, *int32, *int32) uintptr { return 0 },
		streamStop: func(uint64) {
			close(stopping)
			<-release
		},
		streamFit: func(uint64, int32, int32) int32 {
			t.Error("a late rotation reached the released phone screen")
			return 1
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	ctrl, err := p.StartWindowStream(ctx, StreamOptions{
		WindowID: protocol.DisplayStreamFlag | 1, FitWidth: 393, FitHeight: 852, Codec: protocol.CodecH264,
	}, func(CapturedFrame) {})
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	done := ctrl.(CaptureWaiter).CaptureDone()
	select {
	case <-stopping:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("capture did not stop")
	}
	select {
	case <-done:
		t.Error("capture signalled completion before releasing the display")
	default:
	}
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("native stop did not signal completion")
	}
	ctrl.(DisplayFitter).SetDisplayFit(852, 393, true)
}

func TestPhoneCaptureExplicitStop(t *testing.T) {
	for _, tc := range []struct{ phone, explicit, immediate bool }{
		{true, true, true}, {true, false, false}, {false, true, false},
	} {
		var immediate bool
		p := &darwinProvider{streamStop: func(uint64) {}, streamStopNow: func(uint64) { immediate = true }}
		ctrl := darwinStreamCtrl{prov: p, phone: tc.phone, done: make(chan struct{})}
		ctx, cancel := context.WithCancelCause(t.Context())
		if tc.explicit {
			cancel(ErrViewerStopped)
		} else {
			cancel(nil)
		}
		ctrl.stop(ctx)
		if immediate != tc.immediate {
			t.Errorf("phone=%t explicit=%t: immediate=%t", tc.phone, tc.explicit, immediate)
		}
	}
}
