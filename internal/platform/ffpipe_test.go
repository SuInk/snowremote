package platform

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

// screenStream is 30 pictures (1920×1080) from the Mac host's own encoder, each after its length.
// The top row of a picture has its number in black and white squares of 100 pixels, lowest bit first.
func screenStream(t *testing.T, name string) (pics [][]byte) {
	t.Helper()
	b, err := os.ReadFile("testdata/screen_" + name + ".bin")
	if err != nil {
		t.Fatal(err)
	}
	for len(b) > 4 {
		n := binary.BigEndian.Uint32(b)
		pics = append(pics, b[4:4+n])
		b = b[4+n:]
	}
	return pics
}

func pictureNumber(frame []byte, bytesPerPixel int) (n int) {
	for bit := range 8 {
		if frame[(50*1920+bit*100+50)*bytesPerPixel] < 100 {
			n |= 1 << bit
		}
	}
	return n
}

// Every picture comes out by itself, before the next goes in: a still screen shows its last change.
func TestFFPipeShowsEachPicture(t *testing.T) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg here")
	}
	for _, tc := range []struct {
		name  string
		codec uint8
		rgba  bool
		bpp   int
	}{
		{"hevc", protocol.CodecHEVC, false, 1},
		{"hevc444", protocol.CodecHEVC, true, 4},
		{"h264", protocol.CodecH264, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := startFFPipe(bin, tc.codec, tc.rgba, 1920, 1080)
			if err != nil {
				t.Fatal(err)
			}
			defer d.close()
			var took []time.Duration
			for i, p := range screenStream(t, tc.name) {
				began := time.Now()
				frame, ok := d.decode(p)
				if !ok || len(frame) != d.frameLen {
					t.Fatalf("picture %d: ok %v, %d bytes", i, ok, len(frame))
				}
				if got := pictureNumber(frame, tc.bpp); got != i {
					t.Fatalf("picture %d in, %d out", i, got)
				}
				took = append(took, time.Since(began))
			}
			first := took[0]
			slices.Sort(took)
			t.Logf("the first in %v, half within %v", first.Round(time.Millisecond), took[len(took)/2].Round(time.Millisecond))
		})
	}
}

// Killed from another goroutine (the window closing), a decode under way ends at once.
func TestFFPipeKill(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	bin := filepath.Join(t.TempDir(), "ffmpeg") // takes pictures and never gives one
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 20\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	d, err := startFFPipe(bin, protocol.CodecHEVC, true, 1920, 1080)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(50*time.Millisecond, d.kill)
	began := time.Now()
	if _, ok := d.decode([]byte("x")); ok {
		t.Fatal("a killed decoder decoded")
	}
	if e := time.Since(began); e < 40*time.Millisecond || e > time.Second {
		t.Fatalf("it took %v to end", e)
	}
	d.close()
	if d.fits(protocol.CodecHEVC, true, 1920, 1080) {
		t.Fatal("a killed decoder is still in use")
	}
}
