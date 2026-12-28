package host

import (
	"testing"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/transport"
)

type handoffPath struct {
	picturePath
	busy bool
	sent []uint32
}

func (p *handoffPath) TrySendVideoFrame(vf protocol.VideoFrame) error {
	if p.busy {
		return transport.ErrFrameSkipped
	}
	p.sent = append(p.sent, vf.FrameSeq)
	return nil
}

type handoffEncoder struct{ requests int }

func (e *handoffEncoder) Update(platform.StreamOptions) {}
func (e *handoffEncoder) RequestKeyframe()              { e.requests++ }

func TestRelayKeepsVideoUntilDirectAcceptsKeyframe(t *testing.T) {
	for _, codec := range []uint8{protocol.CodecH264, protocol.CodecHEVC} {
		enc := &handoffEncoder{}
		ws := &winStream{ctrl: enc}
		c := &clientConn{abr: newAdaptiveController(false), h264Out: make(chan protocol.VideoFrame, 8)}
		frame := platform.CapturedFrame{Codec: codec, Keyframe: true}
		c.sendVideoVia(ws, frame, wayWebSocket, nil)
		direct := &handoffPath{busy: true}
		for i := 2; i <= 6; i++ {
			frame.Keyframe = i == 4 // first switch fails, next delta still decodes
			c.sendVideoVia(ws, frame, wayWebRTC, direct)
		}
		if enc.requests == 0 || ws.needKey.Load() || ws.way.Load() != wayWebSocket || len(c.h264Out) != 6 {
			t.Fatalf("codec %d: relay interrupted while direct was busy, sent %d frames", codec, len(c.h264Out))
		}
		for seq := uint32(1); seq <= 6; seq++ {
			if got := (<-c.h264Out).FrameSeq; got != seq {
				t.Fatalf("got frame %d, want %d", got, seq)
			}
		}
		direct.busy = false
		frame.Keyframe = true
		c.sendVideoVia(ws, frame, wayWebRTC, direct)
		frame.Keyframe = false
		c.sendVideoVia(ws, frame, wayWebRTC, direct)
		if ws.way.Load() != wayWebRTC || len(c.h264Out) != 0 || len(direct.sent) != 2 || direct.sent[0] != 7 || direct.sent[1] != 8 {
			t.Fatalf("bad switch, direct frames %v", direct.sent)
		}
		// The direct path has disappeared. A delta cannot restart the relay.
		c.sendVideoVia(ws, frame, wayWebSocket, nil)
		if !ws.needKey.Load() || len(c.h264Out) != 0 {
			t.Fatal("orphan delta sent")
		}
		frame.Keyframe = true
		c.sendVideoVia(ws, frame, wayWebSocket, nil)
		if ws.way.Load() != wayWebSocket || len(c.h264Out) != 1 {
			t.Fatal("no relay fallback")
		}
	}
}
