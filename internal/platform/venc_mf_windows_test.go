package platform

import (
	"math"
	"runtime"
	"slices"
	"testing"
	"time"
)

// textScreen is a picture like a page of text: thin dark strokes on white, a coloured bar on top,
// and a block that is elsewhere in each.
func textScreen(w, h, n int) []byte {
	pix := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			v := byte(250)
			if y%20 > 5 && (x*7+y/20*13)%11 < 2 && (x/90+y/20)%5 != 0 {
				v = 30
			}
			b, g, r := v, v, v
			if y < 40 {
				b, g, r = 200, 90, 20
			}
			if x > n*24%(w-80) && x < n*24%(w-80)+80 && y > h/2 && y < h/2+80 {
				b, g, r = 40, 60, 220
			}
			i := (y*w + x) * 4
			pix[i], pix[i+1], pix[i+2] = b, g, r
		}
	}
	return pix
}

// What the encoder makes, the decoder shows: each picture at once, a keyframe when asked for, the
// text sharp once it stands still.
func TestWindowsEncoder(t *testing.T) {
	checkEncoder(t, false, [][2]int{{738, 1440}, {1920, 1080}, {2560, 1440}})
}

// The same of the graphics card's, where there is one.
func TestCardEncoder(t *testing.T) {
	checkEncoder(t, true, [][2]int{{738, 1440}, {1920, 1080}, {3840, 2160}})
}

func checkEncoder(t *testing.T, card bool, sizes [][2]int) {
	if err := mfStart(); err != nil {
		t.Skipf("no Media Foundation here: %v", err)
	}
	runtime.LockOSThread() // for good: COM stays on it
	const multithreaded = 0
	pCoInitializeEx.Call(0, multithreaded)
	for _, size := range sizes {
		w, h := size[0], size[1]
		rate := videoBitrate(w, h, 84, 60, false)
		e, err := newWinEncoder(w, h, rate, 60, card)
		if err != nil {
			t.Fatal(err)
		}
		if e.onCard() != card {
			t.Skip("the graphics card here has no encoder")
		}
		d, err := newMFDecoder(w, h, false)
		if err != nil {
			t.Fatal(err)
		}
		var pic VideoPicture
		var took []time.Duration
		var moving, still, keys int
		var pix []byte
		want := make([]byte, w*h*3/2)
		for i := range 45 {
			if i < 30 {
				pix = textScreen(w, h, i)
			}
			began := time.Now()
			data, key, err := e.encodeNV12(func(dst []byte) { toNV12(dst, w, pix, w*4, w, h, winLayout) }, i == 20)
			took = append(took, time.Since(began))
			if err != nil || len(data) == 0 {
				t.Fatalf("%d×%d picture %d: %d bytes, %v", w, h, i, len(data), err)
			}
			if key != (i == 0 || i == 20) || key && h264Headers(data) == nil {
				t.Fatalf("%d×%d picture %d: keyframe %v", w, h, i, key)
			}
			if key {
				keys += len(data)
			} else if i < 30 {
				moving += len(data)
			} else {
				still += len(data)
			}
			if got, err := d.decode(plainH264(data), &pic); err != nil || !got {
				t.Fatalf("%d×%d picture %d doesn't decode: %v %v", w, h, i, got, err)
			}
			if i != 0 && i != 29 && i != 44 {
				continue
			}
			toNV12(want, w, pix, w*4, w, h, winLayout)
			var sum float64
			for y := range h {
				for x := range w {
					diff := float64(pic.Y[y*pic.YStride+x]) - float64(want[y*w+x])
					sum += diff * diff
				}
			}
			psnr := 10 * math.Log10(255*255/max(1e-9, sum/float64(w*h)))
			t.Logf("%d×%d picture %d: %.1f dB, BT.709 %v", w, h, i, psnr, pic.BT709)
			if !pic.BT709 {
				t.Errorf("not marked as BT.709")
			}
			if i == 44 && psnr < 36 {
				t.Errorf("%d×%d still blurred when nothing moves: %.1f dB", w, h, psnr)
			}
		}
		slices.Sort(took)
		t.Logf("%d×%d at %d kbit/s: half within %v, all within %v; %d KB a keyframe, %d KB moving, %d KB still",
			w, h, rate/1000, took[len(took)/2].Round(100*time.Microsecond), took[len(took)-1].Round(100*time.Microsecond),
			keys/2048, moving/28/1024, still/15/1024)
		e.close()
		d.close()
	}
}

// Every encoder tells its name: Windows' own here too, so that it is tried without a graphics card.
func TestEncoderNames(t *testing.T) {
	onCOMThread()
	for _, kind := range []uintptr{0x1, 0x4 | 0x40} { // Windows' own, the cards'
		acts := h264Encoders(kind)
		if kind == 0x1 && len(acts) == 0 {
			t.Error("Windows has no H.264 encoder")
		}
		for i := range acts {
			name := friendlyName(acts[i])
			if t.Logf("%q: %s", name, encoderBrand(name)); name == "" {
				t.Error("an encoder without a name")
			}
			comFree(&acts[i])
		}
	}
}
