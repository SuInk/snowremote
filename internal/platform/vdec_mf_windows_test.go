package platform

import (
	"runtime"
	"slices"
	"testing"
	"time"
)

// Windows' own decoder, on the graphics card where there is one and on the processor: every picture
// comes out by itself, before the next goes in.
func TestWindowsDecoderShowsEachPicture(t *testing.T) {
	if err := mfStart(); err != nil {
		t.Skipf("no Media Foundation here: %v", err)
	}
	if !mfAvailable() {
		t.Fatal("Media Foundation without its H.264 decoder")
	}
	for _, gpu := range []bool{true, false} {
		name := map[bool]string{true: "card", false: "processor"}[gpu]
		t.Run(name, func(t *testing.T) {
			runtime.LockOSThread() // for good: COM stays on it
			const multithreaded = 0
			pCoInitializeEx.Call(0, multithreaded)
			d, err := newMFDecoder(1920, 1080, gpu)
			if err != nil && gpu {
				t.Skipf("no decoding on this graphics card: %v", err)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer d.close()
			var pic VideoPicture
			var took []time.Duration
			for i, p := range screenStream(t, "h264") {
				began := time.Now()
				got, err := d.decode(p, &pic)
				if err != nil || !got {
					t.Fatalf("picture %d: %v %v", i, got, err)
				}
				took = append(took, time.Since(began))
				checkPicture(t, &pic, i)
			}
			first := took[0]
			slices.Sort(took)
			t.Logf("the first in %v, half within %v", first.Round(100*time.Microsecond), took[len(took)/2].Round(100*time.Microsecond))
		})
	}
}

func checkPicture(t *testing.T, pic *VideoPicture, i int) {
	t.Helper()
	if pic.W != 1920 || pic.H != 1080 || !pic.BT709 {
		t.Fatalf("picture %d is %d×%d, BT.709 %v", i, pic.W, pic.H, pic.BT709)
	}
	if n := pictureNumber(pic.Y, 1); n != i {
		t.Fatalf("picture %d in, %d out", i, n)
	}
}

// The app's own way in: a stream starts at a keyframe, and again after a reset.
func TestWindowsDecodeVideo(t *testing.T) {
	if !nativeVideo() {
		t.Skip("no decoder of Windows' own here")
	}
	_, ffHEVC := ffmpegCaps()
	if !ffHEVC && (CanDecodeVideoRGBA() || CanDecodeHEVC()) {
		t.Fatal("would ask for video that neither Windows' decoder nor ffmpeg takes")
	}
	pics := screenStream(t, "h264")
	SetVideoFrameHint(1920, 1080)
	var pic VideoPicture
	for range 3 {
		if rc := DecodeVideo(pics[1], false, &pic); rc != -1 {
			t.Fatalf("started without a keyframe: %d", rc)
		}
		for i := range 10 {
			if rc := DecodeVideo(pics[i], false, &pic); rc != 1 {
				t.Fatalf("picture %d: %d", i, rc)
			}
			checkPicture(t, &pic, i)
		}
		ResetVideoDecoder()
	}
	t.Logf("decoded in %s", VideoDecoderKind())
}
