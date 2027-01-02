//go:build (linux && !android) || windows

package platform

import (
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"anyremote/internal/protocol"
)

type VideoPicture struct {
	W, H              int
	Y, UV             []byte
	YStride, UVStride int
	BT709             bool
}

var (
	ffmpegOnce sync.Once
	ffmpegBin  string

	ffmpegCapsOnce sync.Once
	ffmpegH264OK   bool
	ffmpegHEVCOK   bool

	vdecHintW        atomic.Int32
	vdecHintH        atomic.Int32
	lastDecodeFFmpeg atomic.Bool
)

func ffmpegCaps() (h264, hevc bool) {
	ffmpegCapsOnce.Do(func() {
		ffmpegH264OK, ffmpegHEVCOK = probeFFmpegDecoders(findFFmpeg())
	})
	return ffmpegH264OK, ffmpegHEVCOK
}

func findFFmpeg() string {
	ffmpegOnce.Do(func() {
		name := "ffmpeg"
		if runtime.GOOS == "windows" {
			name = "ffmpeg.exe"
		}
		if exe, err := os.Executable(); err == nil && exe != "" {
			local := filepath.Join(filepath.Dir(exe), name)
			if st, err := os.Stat(local); err == nil && !st.IsDir() {
				ffmpegBin = local
				return
			}
		}
		if lp, err := exec.LookPath(name); err == nil {
			ffmpegBin = lp
		}
	})
	return ffmpegBin
}

// SetVideoFrameHint informs the software/FFmpeg decoder of the incoming VideoFrame's width and height.
func SetVideoFrameHint(w, h int) {
	if w > 0 && h > 0 {
		vdecHintW.Store(int32(w))
		vdecHintH.Store(int32(h))
	}
}

// Windows' own decoder (vdec_mf_windows.go) goes first; ffmpeg, where it is installed, decodes for
// Linux and for a Windows without one.

// The largest pictures Windows' decoder takes.
const nativeMaxW, nativeMaxH = 4096, 2304

// VideoDecoderKind: ffmpeg is run without the graphics card.
func VideoDecoderKind() string {
	if !lastDecodeFFmpeg.Load() && nativeVideo() && nativeOnGPU() {
		return "hardware"
	}
	return "software"
}

func CanDecodeH264() bool {
	if nativeVideo() {
		return true
	}
	h264, _ := ffmpegCaps()
	return h264
}

// PreferH264 reports whether default auto codec selection should prefer H.264
// over software HEVC (Windows Media Foundation hardware H.264 vs bundled ffmpeg HEVC).
func PreferH264() bool { return nativeVideo() }

func CanDecodeVideo() bool {
	if nativeVideo() {
		return true
	}
	h264, hevc := ffmpegCaps()
	return h264 || hevc
}

func CanDecodeVideoRGBA() bool {
	_, hevc := ffmpegCaps()
	return hevc
}

// CanDecodeHEVC says whether to ask for HEVC; H.264 otherwise.
func CanDecodeHEVC() bool {
	_, hevc := ffmpegCaps()
	return hevc
}

// MaxVideoSize is the largest picture the decoder takes; 0, 0 when it has no limit to mind.
func MaxVideoSize() (w, h int) {
	if nativeVideo() {
		return nativeMaxW, nativeMaxH
	}
	return 0, 0
}

var (
	ffDecMu sync.Mutex // held while a picture is decoded
	ffDec   *ffPipe
	ffNow   atomic.Pointer[ffPipe] // ffDec, to end it without waiting
)

// ResetVideoDecoder ends the decoder; the next one starts with a keyframe. It doesn't wait for a
// picture being decoded: the window's own thread calls it.
func ResetVideoDecoder() {
	nativeReset()
	d := ffNow.Load()
	if d == nil {
		return
	}
	d.kill()
	go func() {
		ffDecMu.Lock()
		defer ffDecMu.Unlock()
		if ffDec == d {
			closeFFDecoderLocked()
		}
	}()
}

func closeFFDecoderLocked() {
	if ffDec != nil {
		ffDec.close()
		ffDec = nil
		ffNow.Store(nil)
	}
}

func decodeWithFFmpeg(data []byte, hevc, rgba bool) ([]byte, int, int, int) {
	bin := findFFmpeg()
	w, h := int(vdecHintW.Load()), int(vdecHintH.Load())
	if len(data) == 0 || bin == "" || w <= 0 || h <= 0 {
		return nil, 0, 0, -1
	}
	codec := uint8(protocol.CodecH264)
	if hevc {
		codec = protocol.CodecHEVC
	}

	ffDecMu.Lock()
	defer ffDecMu.Unlock()

	if ffDec == nil || !ffDec.fits(codec, rgba, w, h) {
		if !protocol.VideoIsKeyframe(codec, data) {
			return nil, 0, 0, -1
		}
		closeFFDecoderLocked()
		d, err := startFFPipe(bin, codec, rgba, w, h)
		if err != nil {
			return nil, 0, 0, -1
		}
		ffDec = d
		ffNow.Store(d)
	}
	raw, ok := ffDec.decode(data)
	if !ok {
		closeFFDecoderLocked()
		return nil, 0, 0, -1
	}
	return raw, w, h, 1
}

func DecodeVideo(data []byte, hevc bool, pic *VideoPicture) int {
	if pic == nil {
		return -1
	}
	if len(data) == 0 {
		return -1
	}
	if !hevc && nativeVideo() {
		lastDecodeFFmpeg.Store(false)
		return nativeDecode(data, int(vdecHintW.Load()), int(vdecHintH.Load()), pic)
	}
	lastDecodeFFmpeg.Store(true)
	raw, w, h, rc := decodeWithFFmpeg(data, hevc, false)
	if rc != 1 {
		return rc
	}
	yLen := w * h
	uvStride := 2 * ((w + 1) / 2)
	uvLen := uvStride * ((h + 1) / 2)
	if cap(pic.Y) < yLen {
		pic.Y = make([]byte, yLen)
	} else {
		pic.Y = pic.Y[:yLen]
	}
	if cap(pic.UV) < uvLen {
		pic.UV = make([]byte, uvLen)
	} else {
		pic.UV = pic.UV[:uvLen]
	}
	copy(pic.Y, raw[:yLen])
	copy(pic.UV, raw[yLen:yLen+uvLen])
	pic.W, pic.H = w, h
	pic.YStride, pic.UVStride = w, uvStride
	pic.BT709 = true
	return 1
}

func DecodeVideoRGBA(data []byte, hevc bool, out **image.RGBA) int {
	if out == nil {
		return -1
	}
	lastDecodeFFmpeg.Store(true)
	raw, w, h, rc := decodeWithFFmpeg(data, hevc, true)
	if rc != 1 {
		return rc
	}
	if *out == nil || (*out).Rect.Dx() != w || (*out).Rect.Dy() != h || cap((*out).Pix) < len(raw) {
		*out = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	copy((*out).Pix, raw)
	return 1
}

// ScreenHz is how often this computer's screen refreshes, as far as streams go.
func ScreenHz() int { return 60 }
