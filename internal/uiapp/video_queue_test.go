package uiapp

import (
	"testing"

	"anyremote/internal/protocol"
)

func TestQueueVideoWaitsForKeyframeAfterOverflow(t *testing.T) {
	a := &App{videoQ: make(chan queuedVideo, 2)}
	a.resetVideoQueue(&videoDecodeStream{windowID: 7})
	idr := []byte{0, 0, 0, 1, 5, 0x88}
	delta := []byte{0, 0, 0, 1, 1, 0x9a}

	// Fill queue and trigger overflow.
	a.queueVideo(protocol.VideoFrame{WindowID: 7, Codec: protocol.CodecH264, FrameSeq: 1, Data: idr})
	a.queueVideo(protocol.VideoFrame{WindowID: 7, Codec: protocol.CodecH264, FrameSeq: 2, Data: delta})
	a.queueVideo(protocol.VideoFrame{WindowID: 7, Codec: protocol.CodecH264, FrameSeq: 3, Data: delta})

	if len(a.videoQ) != 0 {
		t.Fatalf("expected overflow to drain stale frames, got %d", len(a.videoQ))
	}

	// Subsequent orphan delta must not enter the queue before a keyframe arrives.
	a.queueVideo(protocol.VideoFrame{WindowID: 7, Codec: protocol.CodecH264, FrameSeq: 4, Data: delta})
	if len(a.videoQ) != 0 {
		t.Fatalf("orphan delta queued before keyframe: %d", len(a.videoQ))
	}

	// Next keyframe resumes delivery and allows following deltas.
	a.queueVideo(protocol.VideoFrame{WindowID: 7, Codec: protocol.CodecH264, FrameSeq: 5, Data: idr})
	a.queueVideo(protocol.VideoFrame{WindowID: 7, Codec: protocol.CodecH264, FrameSeq: 6, Data: delta})
	if len(a.videoQ) != 2 {
		t.Fatalf("expected keyframe + delta in queue, got %d", len(a.videoQ))
	}
	if first := <-a.videoQ; first.FrameSeq != 5 {
		t.Fatalf("first frame seq = %d, want 5", first.FrameSeq)
	}
}

func TestVideoStreamReleaseAndReopen(t *testing.T) {
	for name, stop := range map[string]func(*App){
		"leave":      (*App).leaveStreamToBrowser,
		"disconnect": (*App).disconnectRemote,
	} {
		t.Run(name, func(t *testing.T) {
			a := &App{mode: modeWindowStream, videoQ: make(chan queuedVideo, 2), pendingUI: make(chan func(), 2)}
			key := protocol.VideoFrame{WindowID: 7, Codec: protocol.CodecH264, Data: []byte{0, 0, 0, 1, 5, 0x88}}
			old := &videoDecodeStream{windowID: 7}
			a.resetVideoQueue(old)
			a.queueVideo(key)
			a.postVideo(old, func() { t.Error("old stream updated reopened window") })
			stop(a)
			a.queueVideo(key)
			if a.videoStream.Load() != nil || len(a.videoQ) != 0 {
				t.Fatal("closed stream retained buffers or accepted a late frame")
			}

			fresh := &videoDecodeStream{windowID: 7}
			a.resetVideoQueue(fresh)
			a.queueVideo(key)
			if len(a.videoQ) != 1 || (<-a.videoQ).stream != fresh {
				t.Fatal("reopened window did not receive its own frame")
			}
			applied := false
			a.postVideo(fresh, func() { applied = true })
			for len(a.pendingUI) > 0 {
				(<-a.pendingUI)()
			}
			if !applied {
				t.Fatal("new stream update was discarded")
			}
		})
	}
}
