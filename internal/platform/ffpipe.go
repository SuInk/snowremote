package platform

import (
	"io"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"anyremote/internal/protocol"
	"anyremote/internal/quietexec"
)

// ffPipe decodes a stream of H.264 or HEVC pictures with an ffmpeg program kept running: pictures
// go in one by one and come out as raw frames of one size.
type ffPipe struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	aud      []byte // tells ffmpeg the picture before it is complete
	codec    uint8
	rgba     bool
	w, h     int
	frameLen int

	mu   sync.Mutex
	last []byte        // the newest frame out, until taken
	out  int           // frames out since last taken
	news chan struct{} // a frame came out
	done chan struct{} // ffmpeg ended

	pending     int       // pictures in whose frames are not out yet
	behindSince time.Time // since when some always were
	shown       bool      // a frame has come out
	killed      atomic.Bool
}

const (
	ffFirstWait = 5 * time.Second // ffmpeg may start slowly: a virus scanner reads it first
	ffWait      = time.Second
	ffMoreWait  = 100 * time.Millisecond // for the newest frame, once an older one is out
	ffBehind    = 2 * time.Second
)

// ffArgs are ffmpeg's arguments for a picture out as soon as it is in.
//
// Not -fflags nobuffer: it throws away what ffmpeg read to learn about the stream, which is the
// keyframe, and nothing after it can be decoded. Threads that take a picture each hold pictures
// back, so decoding shares out a picture's slices, and the output (rawvideo has threads too) has one.
func ffArgs(codec uint8, rgba bool) []string {
	in, pix := "h264", "nv12"
	if codec == protocol.CodecHEVC {
		in = "hevc"
	}
	if rgba {
		pix = "rgba"
	}
	return []string{
		"-hide_banner", "-loglevel", "quiet",
		"-flags", "low_delay",
		"-probesize", "32", "-analyzeduration", "0",
		"-threads", "4", "-thread_type", "slice",
		"-f", in, "-i", "pipe:0",
		"-threads", "1", "-flush_packets", "1",
		"-f", "rawvideo", "-pix_fmt", pix, "pipe:1",
	}
}

func startFFPipe(bin string, codec uint8, rgba bool, w, h int) (*ffPipe, error) {
	d := &ffPipe{
		cmd:      quietexec.Command(bin, ffArgs(codec, rgba)...),
		aud:      []byte{0, 0, 0, 1, 0x09, 0xf0},
		codec:    codec,
		rgba:     rgba,
		w:        w,
		h:        h,
		frameLen: w*h + 2*((w+1)/2)*((h+1)/2),
		news:     make(chan struct{}, 1),
		done:     make(chan struct{}),
	}
	if codec == protocol.CodecHEVC {
		d.aud = []byte{0, 0, 0, 1, 0x46, 0x01, 0x50}
	}
	if rgba {
		d.frameLen = w * h * 4
	}
	var err error
	if d.stdin, err = d.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	stdout, err := d.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := d.cmd.Start(); err != nil {
		return nil, err
	}
	go d.read(stdout)
	return d, nil
}

// read takes every frame at once, so ffmpeg never waits to be rid of one.
func (d *ffPipe) read(r io.Reader) {
	defer close(d.done)
	for {
		buf := make([]byte, d.frameLen)
		if _, err := io.ReadFull(r, buf); err != nil {
			return
		}
		d.mu.Lock()
		d.last = buf
		d.out++
		d.mu.Unlock()
		select {
		case d.news <- struct{}{}:
		default:
		}
	}
}

func (d *ffPipe) fits(codec uint8, rgba bool, w, h int) bool {
	return !d.killed.Load() && d.codec == codec && d.rgba == rgba && d.w == w && d.h == h
}

// kill ends ffmpeg from any goroutine; a decode under way returns at once.
func (d *ffPipe) kill() {
	d.killed.Store(true)
	_ = d.cmd.Process.Kill()
}

func (d *ffPipe) close() {
	d.kill()
	_ = d.stdin.Close()
	<-d.done
	_ = d.cmd.Wait()
}

// decode puts one picture in and returns the newest frame out, its own unless ffmpeg is behind.
// Not ok: ffmpeg is no use any more, and the next picture must be a keyframe for a new one.
func (d *ffPipe) decode(data []byte) (frame []byte, ok bool) {
	d.pending++
	if _, err := d.stdin.Write(data); err != nil {
		return nil, false
	}
	if _, err := d.stdin.Write(d.aud); err != nil {
		return nil, false
	}
	wait := ffWait
	if !d.shown {
		wait = ffFirstWait
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		d.mu.Lock()
		if d.last != nil {
			if frame == nil {
				timer.Reset(ffMoreWait)
			}
			frame, d.last = d.last, nil
			d.pending = max(0, d.pending-d.out)
			d.out = 0
			d.shown = true
		}
		d.mu.Unlock()
		if d.pending == 0 {
			d.behindSince = time.Time{}
			return frame, true
		}
		select {
		case <-d.news:
		case <-d.done:
			return nil, false
		case <-timer.C:
			if frame == nil {
				return nil, false
			}
			// Behind, or pictures that couldn't be decoded never come out: start again before long.
			if d.behindSince.IsZero() {
				d.behindSince = time.Now()
			}
			return frame, time.Since(d.behindSince) < ffBehind
		}
	}
}
