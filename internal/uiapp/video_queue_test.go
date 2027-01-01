package uiapp

import (
	"testing"

	"anyremote/internal/protocol"
)

func TestQueueVideoWaitsForKeyframeAfterOverflow(t *testing.T) {
	a := &App{videoQ: make(chan protocol.VideoFrame, 2)}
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
