//go:build linux && !android

package platform

import (
	"bytes"
	"testing"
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
