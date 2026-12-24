//go:build (linux && !android) || windows

package platform

import (
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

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

	vdecHintW atomic.Int32
	vdecHintH atomic.Int32
)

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

// VideoDecoderKind: ffmpeg is run without the graphics card.
func VideoDecoderKind() string { return "software" }

func CanDecodeVideo() bool     { return findFFmpeg() != "" }
func CanDecodeVideoRGBA() bool { return findFFmpeg() != "" }

type ffPipeDecoder struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	framesCh chan []byte
	hevc     bool
	rgba     bool
	w, h     int
	frameLen int
}

var (
	ffDecMu sync.Mutex
	ffDec   *ffPipeDecoder
)

func ResetVideoDecoder() {
	ffDecMu.Lock()
	defer ffDecMu.Unlock()
	closeFFDecoderLocked()
}

func closeFFDecoderLocked() {
	if ffDec == nil {
		return
	}
	_ = ffDec.stdin.Close()
	if ffDec.cmd != nil && ffDec.cmd.Process != nil {
		_ = ffDec.cmd.Process.Kill()
		_, _ = ffDec.cmd.Process.Wait()
	}
	ffDec = nil
}

func ensureFFDecoderLocked(hevc, rgba bool, w, h int) (*ffPipeDecoder, error) {
	if ffDec != nil && ffDec.hevc == hevc && ffDec.rgba == rgba && ffDec.w == w && ffDec.h == h {
		return ffDec, nil
	}
	closeFFDecoderLocked()

	bin := findFFmpeg()
	if bin == "" {
		return nil, os.ErrNotExist
	}
	inFmt := "h264"
	if hevc {
		inFmt = "hevc"
	}
	pixFmt := "nv12"
	frameLen := w*h + 2*((w+1)/2)*((h+1)/2)
	if rgba {
		pixFmt = "rgba"
		frameLen = w * h * 4
	}

	cmd := exec.Command(
		bin,
		"-hide_banner",
		"-loglevel", "quiet",
		"-fflags", "nobuffer",
		"-flags", "low_delay",
		"-threads", "2",
		"-f", inFmt,
		"-i", "pipe:0",
		"-f", "rawvideo",
		"-pix_fmt", pixFmt,
		"pipe:1",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}

	d := &ffPipeDecoder{
		cmd:      cmd,
		stdin:    stdin,
		framesCh: make(chan []byte, 2),
		hevc:     hevc,
		rgba:     rgba,
		w:        w,
		h:        h,
		frameLen: frameLen,
	}
	go func(r io.Reader, n int, ch chan<- []byte) {
		defer close(ch)
		for {
			buf := make([]byte, n)
			if _, err := io.ReadFull(r, buf); err != nil {
				return
			}
			ch <- buf
		}
	}(stdout, frameLen, d.framesCh)

	ffDec = d
	return d, nil
}

var (
	h264AUD = []byte{0x00, 0x00, 0x00, 0x01, 0x09, 0xf0}
	hevcAUD = []byte{0x00, 0x00, 0x00, 0x01, 0x46, 0x01, 0x50}
)

func decodeWithFFmpeg(data []byte, hevc, rgba bool) ([]byte, int, int, int) {
	if len(data) == 0 || findFFmpeg() == "" {
		return nil, 0, 0, -1
	}
	w, h := int(vdecHintW.Load()), int(vdecHintH.Load())
	if w <= 0 || h <= 0 {
		return nil, 0, 0, -1
	}
	codec := uint8(protocol.CodecH264)
	if hevc {
		codec = protocol.CodecHEVC
	}

	ffDecMu.Lock()
	defer ffDecMu.Unlock()

	if ffDec == nil || ffDec.hevc != hevc || ffDec.rgba != rgba || ffDec.w != w || ffDec.h != h {
		if !protocol.VideoIsKeyframe(codec, data) {
			return nil, 0, 0, -1
		}
	}
	d, err := ensureFFDecoderLocked(hevc, rgba, w, h)
	if err != nil {
		return nil, 0, 0, -1
	}

	aud := h264AUD
	if hevc {
		aud = hevcAUD
	}
	if _, err := d.stdin.Write(data); err != nil {
		closeFFDecoderLocked()
		return nil, 0, 0, -1
	}
	if _, err := d.stdin.Write(aud); err != nil {
		closeFFDecoderLocked()
		return nil, 0, 0, -1
	}

	select {
	case raw, ok := <-d.framesCh:
		if !ok || len(raw) != d.frameLen {
			closeFFDecoderLocked()
			return nil, 0, 0, -1
		}
		return raw, w, h, 1
	case <-time.After(250 * time.Millisecond):
		closeFFDecoderLocked()
		return nil, 0, 0, -1
	}
}

func DecodeVideo(data []byte, hevc bool, pic *VideoPicture) int {
	if pic == nil {
		return -1
	}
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
