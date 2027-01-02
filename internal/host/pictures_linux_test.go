//go:build linux && !android

package host

import (
	"testing"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

func TestLinuxStreamEncoderKind(t *testing.T) {
	for _, tc := range []struct {
		name   string
		codec  uint8
		onCard bool
		want   string
	}{
		{"", protocol.CodecH264, false, "hardware"},
		{"x264", protocol.CodecH264, false, "software"},
		{"NVENC", protocol.CodecH264, true, "hardware"},
		{"VA-API", protocol.CodecH264, true, "hardware"},
		{"", protocol.CodecJPEG, false, "software"},
	} {
		c := &clientConn{srv: &Server{}}
		c.statCodec.Store(uint32(tc.codec))
		c.noteMade(platform.CapturedFrame{Codec: tc.codec, Made: platform.PictureMaker{Capture: "X11", Encoder: tc.name, OnCard: tc.onCard}})
		st := protocol.StreamStats{ClientIP: "127.0.0.1"}
		c.describeStream(&st, wayWebSocket)
		if st.Encoder != tc.want || st.EncoderIs != tc.name {
			t.Errorf("codec %d, %q: reported %q / %q, want %q / %q", tc.codec, tc.name, st.Encoder, st.EncoderIs, tc.want, tc.name)
		}
	}
}
