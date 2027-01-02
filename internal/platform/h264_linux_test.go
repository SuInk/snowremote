//go:build linux && !android

package platform

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"anyremote/internal/protocol"
)

func TestAnnexBAUSplitter(t *testing.T) {
	// Frame 1: AUD + SPS(7) + PPS(8) + IDR(5)
	// Frame 2: AUD + non-IDR(1)
	// Frame 3: non-IDR(1) with first_mb_in_slice=0 (0x80)
	f1 := []byte{
		0, 0, 0, 1, 0x09, 0x10,
		0, 0, 0, 1, 0x67, 0x42, 0x00, 0x1E,
		0, 0, 0, 1, 0x68, 0xCE, 0x38, 0x80,
		0, 0, 0, 1, 0x65, 0x88, 0x84, 0x01,
	}
	f2 := []byte{
		0, 0, 0, 1, 0x09, 0x30,
		0, 0, 1, 0x41, 0x9A, 0x02,
	}
	f3 := []byte{
		0, 0, 0, 1, 0x41, 0x80, 0x03,
	}
	stream := append(append(append([]byte{}, f1...), f2...), f3...)

	type unit struct {
		data []byte
		key  bool
	}
	var got []unit
	var sp annexBAUSplitter
	// Feed in small irregular chunks to verify boundary handling.
	for i := 0; i < len(stream); i += 5 {
		end := min(len(stream), i+5)
		sp.push(stream[i:end], func(data []byte, key bool) {
			got = append(got, unit{data: data, key: key})
		})
	}
	sp.flush(func(data []byte, key bool) {
		got = append(got, unit{data: data, key: key})
	})

	if len(got) != 3 {
		t.Fatalf("got %d units, want 3", len(got))
	}
	if !got[0].key || !bytes.Equal(got[0].data, f1) {
		t.Fatalf("frame 1 mismatch: key=%v len=%d", got[0].key, len(got[0].data))
	}
	if got[1].key || !bytes.Equal(got[1].data, f2) {
		t.Fatalf("frame 2 mismatch: key=%v len=%d", got[1].key, len(got[1].data))
	}
	if got[2].key || !bytes.Equal(got[2].data, f3) {
		t.Fatalf("frame 3 mismatch: key=%v len=%d", got[2].key, len(got[2].data))
	}
}

func TestH264BitrateKbpsBounds(t *testing.T) {
	low := h264BitrateKbps(640, 360, 15, 30, false)
	if low < 600 || low > 24000 {
		t.Fatalf("unexpected low bitrate: %d", low)
	}
	high := h264BitrateKbps(3840, 2160, 60, 100, true)
	if high != 24000 {
		t.Fatalf("expected capped high bitrate 24000, got %d", high)
	}
}

// Exercise the same command as a real probe, without requiring an NVIDIA card or FFmpeg.
func TestLinuxH264EncoderProbe(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "ffmpeg")
	// Reject the unsupported NVENC option, the undersized frame and the
	// demuxer flag that drops the probe's only input frame.
	const script = `#!/bin/sh
case " $* " in
  *" -repeat-headers "*|*" -fflags nobuffer "*) exit 1 ;;
esac
case " $* " in
  *" -s 256x256 "*) ;;
  *) exit 1 ;;
esac
[ "$(wc -c)" -eq 262144 ] || exit 1
case " $* " in
  *" -c:v h264_nvenc "*|*" -c:v libx264 "*) printf 'fake encoded frame' ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	for _, encoder := range []string{"h264_nvenc", "libx264"} {
		if !testLinuxEncoder(linuxH264Backend{ffmpeg: bin, encoder: encoder}) {
			t.Errorf("probe failed for %s", encoder)
		}
	}
	if testLinuxEncoder(linuxH264Backend{ffmpeg: bin, encoder: "h264_vaapi"}) {
		t.Fatal("accepted a probe without encoded output")
	}
}

func TestX11StreamUpdateKeepsCodec(t *testing.T) {
	for _, codec := range []uint8{protocol.CodecH264, protocol.CodecHEVC, protocol.CodecHEVC444, protocol.CodecJPEG, 0} {
		ctrl := x11StreamCtrl{opts: StreamOptions{WindowID: 7, Codec: codec}}
		for _, fps := range []int{30, 60} {
			ctrl.Update(StreamOptions{Quality: 70, MaxFPS: fps})
			if got := ctrl.get(); got.Codec != codec || got.WindowID != 7 || got.MaxFPS != fps || got.Quality != 70 {
				t.Fatalf("codec %d, update %d: %+v", codec, fps, got)
			}
		}
		ctrl.Update(StreamOptions{Codec: protocol.CodecJPEG})
		if got := ctrl.get().Codec; got != protocol.CodecJPEG {
			t.Errorf("explicit JPEG ignored: got %d", got)
		}
	}
}
