package clientconn

import (
	"slices"
	"testing"

	"anyremote/internal/protocol"
)

func TestLateRelayFrameDoesNotDisplaceDirectKeyframe(t *testing.T) {
	var seen []uint32
	c := &Client{}
	c.setCallbacks(Callbacks{OnVideoFrame: func(vf protocol.VideoFrame) { seen = append(seen, vf.FrameSeq) }})
	for _, seq := range []uint32{1, 2, 5, 3, 4, 6} {
		c.acknowledgeAndDeliverFrame(protocol.VideoFrame{WindowID: 1, FrameSeq: seq, Codec: protocol.CodecH264, TimestampUs: uint64(seq) * 16000})
	}
	if !slices.Equal(seen, []uint32{1, 2, 5, 6}) {
		t.Fatal(seen)
	}
}
