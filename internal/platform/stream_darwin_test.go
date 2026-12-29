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
