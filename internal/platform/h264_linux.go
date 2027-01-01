//go:build linux && !android

package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type linuxH264Backend struct {
	ffmpeg  string
	encoder string // "h264_nvenc", "h264_vaapi", "libx264"
	label   string // human-readable name for PictureMaker.Encoder
	onCard  bool
	vaapi   string // render node path when encoder == "h264_vaapi"
}

var (
	linuxH264Once    sync.Once
	linuxH264BackendCached *linuxH264Backend
)

// probeLinuxH264 discovers ffmpeg and the best available H.264 encoder once per process.
func probeLinuxH264() *linuxH264Backend {
	linuxH264Once.Do(func() {
		bin, err := exec.LookPath("ffmpeg")
		if err != nil || bin == "" {
			return
		}
		out, err := exec.Command(bin, "-hide_banner", "-encoders").Output()
		if err != nil {
			return
		}
		encoders := string(out)
		candidates := []linuxH264Backend{
			{ffmpeg: bin, encoder: "h264_nvenc", label: "NVENC", onCard: true},
			{ffmpeg: bin, encoder: "h264_vaapi", label: "VA-API", onCard: true, vaapi: findVAAPIDevice()},
			{ffmpeg: bin, encoder: "libx264", label: "x264", onCard: false},
		}
		for i := range candidates {
			c := candidates[i]
			if !strings.Contains(encoders, c.encoder) {
				continue
			}
			if c.encoder == "h264_vaapi" && c.vaapi == "" {
				continue
			}
			if testLinuxEncoder(c) {
				linuxH264BackendCached = &c
				log.Printf("Linux 视频编码: 已启用 %s（%s，硬件=%v）", c.label, c.encoder, c.onCard)
				return
			}
		}
	})
	return linuxH264BackendCached
}

func findVAAPIDevice() string {
	for _, dev := range []string{"/dev/dri/renderD128", "/dev/dri/renderD129"} {
		if st, err := os.Stat(dev); err == nil && !st.IsDir() {
			return dev
		}
	}
	return ""
}

// testLinuxEncoder runs a tiny 64x64 1-frame smoke encode so broken GPU drivers fall back cleanly.
func testLinuxEncoder(b linuxH264Backend) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	args := buildFFmpegH264Args(b, 64, 64, 30, 75, false)
	cmd := exec.CommandContext(ctx, b.ffmpeg, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return false
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		return false
	}
	_, _ = stdin.Write(make([]byte, 64*64*4))
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		return false
	}
	return out.Len() > 8
}

func h264BitrateKbps(w, h, fps, quality int, boost bool) int {
	pixels := float64(w * h)
	scale := pixels / (1920.0 * 1080.0)
	if scale < 0.25 {
		scale = 0.25
	}
	q := float64(min(100, max(20, quality))) / 75.0
	fpsScale := float64(min(60, max(15, fps))) / 30.0
	kbps := int(3500.0 * scale * q * (0.65 + 0.35*fpsScale))
	if boost {
		kbps = int(float64(kbps) * 1.6)
	}
	return min(24000, max(600, kbps))
}

func buildFFmpegH264Args(b linuxH264Backend, w, h, fps, quality int, boost bool) []string {
	bitrate := fmt.Sprintf("%dk", h264BitrateKbps(w, h, fps, quality, boost))
	gop := strconv.Itoa(max(30, fps*2))
	args := []string{
		"-hide_banner", "-loglevel", "error",
		"-fflags", "nobuffer",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", w, h),
		"-r", strconv.Itoa(max(1, fps)),
		"-i", "pipe:0",
	}
	switch b.encoder {
	case "h264_nvenc":
		args = append(args,
			"-c:v", "h264_nvenc",
			"-preset", "p1",
			"-tune", "ull",
			"-rc", "cbr",
			"-b:v", bitrate,
			"-maxrate", bitrate,
			"-bufsize", bitrate,
			"-bf", "0",
			"-refs", "1",
			"-g", gop,
			"-forced-idr", "1",
			"-repeat-headers", "1",
			"-pix_fmt", "yuv420p",
		)
	case "h264_vaapi":
		args = append(args,
			"-vaapi_device", b.vaapi,
			"-vf", "format=nv12,hwupload",
			"-c:v", "h264_vaapi",
			"-b:v", bitrate,
			"-maxrate", bitrate,
			"-bf", "0",
			"-refs", "1",
			"-g", gop,
		)
	default:
		args = append(args,
			"-c:v", "libx264",
			"-preset", "ultrafast",
			"-tune", "zerolatency",
			"-b:v", bitrate,
			"-maxrate", bitrate,
			"-bufsize", bitrate,
			"-bf", "0",
			"-refs", "1",
			"-g", gop,
			"-pix_fmt", "yuv420p",
			"-x264-params", "ref=1:repeat-headers=1:annexb=1:aud=1:scenecut=0",
		)
	}
	args = append(args,
		"-flags", "low_delay",
		"-flush_packets", "1",
		"-f", "h264",
		"pipe:1",
	)
	return args
}

// linuxH264Stream wraps a running ffmpeg child process that turns RGBA frames into Annex-B H.264 AUs.
type linuxH264Stream struct {
	backend linuxH264Backend
	w, h    int
	fps     int
	quality int
	boost   bool

	cmd    *exec.Cmd
	stdin  io.WriteCloser
	cancel context.CancelFunc
	done   chan struct{}
	closed sync.Once
	dead   bool
	mu     sync.Mutex
}

func startLinuxH264Stream(ctx context.Context, b linuxH264Backend, w, h, fps, quality int, boost bool, onUnit func(data []byte, key bool)) (*linuxH264Stream, error) {
	w = max(16, w&^1)
	h = max(16, h&^1)
	subCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(subCtx, b.ffmpeg, buildFFmpegH264Args(b, w, h, fps, quality, boost)...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		cancel()
		return nil, err
	}
	st := &linuxH264Stream{
		backend: b,
		w:       w,
		h:       h,
		fps:     fps,
		quality: quality,
		boost:   boost,
		cmd:     cmd,
		stdin:   stdin,
		cancel:  cancel,
		done:    make(chan struct{}),
	}
	go func() {
		defer close(st.done)
		defer func() {
			st.mu.Lock()
			st.dead = true
			st.mu.Unlock()
		}()
		splitter := &annexBAUSplitter{}
		buf := make([]byte, 64<<10)
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				splitter.push(buf[:n], onUnit)
			}
			if err != nil {
				splitter.flush(onUnit)
				break
			}
		}
		_ = cmd.Wait()
	}()
	return st, nil
}

func (s *linuxH264Stream) matches(w, h, fps, quality int, boost bool) bool {
	w = max(16, w&^1)
	h = max(16, h&^1)
	return s.w == w && s.h == h && s.fps == fps && s.quality == quality && s.boost == boost
}

func (s *linuxH264Stream) writeRGBA(rgba []byte) error {
	s.mu.Lock()
	dead := s.dead
	s.mu.Unlock()
	if dead {
		return errors.New("ffmpeg encoder exited")
	}
	need := s.w * s.h * 4
	if len(rgba) < need {
		return fmt.Errorf("short RGBA frame: %d < %d", len(rgba), need)
	}
	_, err := s.stdin.Write(rgba[:need])
	return err
}

func (s *linuxH264Stream) close() {
	s.closed.Do(func() {
		_ = s.stdin.Close()
		s.cancel()
		select {
		case <-s.done:
		case <-time.After(500 * time.Millisecond):
			if s.cmd.Process != nil {
				_ = s.cmd.Process.Kill()
			}
		}
	})
}

// annexBAUSplitter splits a continuous Annex-B H.264 byte stream into complete Access Units (frames),
// emitting each AU with whether it contains an IDR keyframe (NAL type 5).
type annexBAUSplitter struct {
	buf    []byte
	au     []byte
	hasVCL bool
	hasIDR bool
}

func (sp *annexBAUSplitter) push(chunk []byte, emit func(data []byte, key bool)) {
	sp.buf = append(sp.buf, chunk...)
	for {
		first, firstLen := findAnnexBStartCode(sp.buf, 0)
		if first < 0 {
			return
		}
		next, _ := findAnnexBStartCode(sp.buf, first+firstLen)
		if next < 0 {
			if first > 0 {
				sp.buf = append(sp.buf[:0], sp.buf[first:]...)
			}
			return
		}
		nalu := sp.buf[first:next]
		sp.handleNALU(nalu, firstLen, emit)
		sp.buf = append(sp.buf[:0], sp.buf[next:]...)
	}
}

func (sp *annexBAUSplitter) flush(emit func(data []byte, key bool)) {
	if first, firstLen := findAnnexBStartCode(sp.buf, 0); first >= 0 && first+firstLen < len(sp.buf) {
		sp.handleNALU(sp.buf[first:], firstLen, emit)
	}
	sp.buf = sp.buf[:0]
	sp.emitCurrent(emit)
}

func (sp *annexBAUSplitter) handleNALU(nalu []byte, startCodeLen int, emit func(data []byte, key bool)) {
	if len(nalu) <= startCodeLen {
		return
	}
	nalType := nalu[startCodeLen] & 0x1F
	startsNewAU := false
	switch nalType {
	case 9: // Access Unit Delimiter
		startsNewAU = sp.hasVCL
	case 7, 8, 6: // SPS, PPS, SEI
		startsNewAU = sp.hasVCL
	case 1, 5: // Non-IDR or IDR VCL slice
		if sp.hasVCL {
			// A new slice header with first_mb_in_slice == 0 starts a new frame (bit 7 == 1 in Exp-Golomb).
			if len(nalu) > startCodeLen+1 && (nalu[startCodeLen+1]&0x80) != 0 {
				startsNewAU = true
			}
		}
	}
	if startsNewAU {
		sp.emitCurrent(emit)
	}
	sp.au = append(sp.au, nalu...)
	if nalType == 1 || nalType == 5 {
		sp.hasVCL = true
		if nalType == 5 {
			sp.hasIDR = true
		}
	}
}

func (sp *annexBAUSplitter) emitCurrent(emit func(data []byte, key bool)) {
	if len(sp.au) == 0 || !sp.hasVCL {
		sp.au = sp.au[:0]
		sp.hasVCL = false
		sp.hasIDR = false
		return
	}
	out := make([]byte, len(sp.au))
	copy(out, sp.au)
	key := sp.hasIDR
	if key {
		out = plainH264(out)
	}
	sp.au = sp.au[:0]
	sp.hasVCL = false
	sp.hasIDR = false
	emit(out, key)
}

func findAnnexBStartCode(b []byte, from int) (idx, length int) {
	for i := from; i+3 <= len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 {
			if b[i+2] == 1 {
				return i, 3
			}
			if i+4 <= len(b) && b[i+2] == 0 && b[i+3] == 1 {
				return i, 4
			}
		}
	}
	return -1, 0
}
