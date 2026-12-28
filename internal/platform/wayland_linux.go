//go:build linux && !android

package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"image"
	"image/jpeg"
	_ "image/png"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/image/draw"

	"anyremote/internal/protocol"
)

const waylandDisplayID = protocol.DisplayStreamFlag | 1

// waylandSession provides pure-Wayland desktop streaming, clipboard, and input when $DISPLAY is unset
// and standard Wayland desktop tools (grim / spectacle / gnome-screenshot, wl-clipboard, ydotool/wtype) exist.
type waylandSession struct {
	name        string
	captureTool string // "grim", "spectacle", "gnome-screenshot"
	wlCopy      string
	wlPaste     string
	ydotool     string
	wtype       string

	sizeMu sync.RWMutex
	width  int
	height int

	clipMu      sync.Mutex
	lastClip    string
	ownClip     string
	lastImgHash uint64
	ownImgHash  uint64
	clipChanges atomic.Int64
}

func probeWaylandSession(waylandDisplay string) *waylandSession {
	if waylandDisplay == "" {
		return nil
	}
	var capTool string
	for _, tool := range []string{"grim", "spectacle", "gnome-screenshot"} {
		if lp, err := exec.LookPath(tool); err == nil && lp != "" {
			capTool = tool
			break
		}
	}
	if capTool == "" {
		return nil
	}
	ws := &waylandSession{
		name:        waylandDisplay,
		captureTool: capTool,
		width:       1920,
		height:      1080,
	}
	ws.wlCopy, _ = exec.LookPath("wl-copy")
	ws.wlPaste, _ = exec.LookPath("wl-paste")
	ws.ydotool, _ = exec.LookPath("ydotool")
	ws.wtype, _ = exec.LookPath("wtype")
	// Probe real display dimensions once at startup if possible.
	if _, w, h, _, err := ws.captureJPEG(1920, 70); err == nil && w > 0 && h > 0 {
		ws.width, ws.height = w, h
	}
	return ws
}

func (ws *waylandSession) hasInput() bool {
	return ws.ydotool != "" || ws.wtype != ""
}

func (ws *waylandSession) dims() (int, int) {
	ws.sizeMu.RLock()
	defer ws.sizeMu.RUnlock()
	return ws.width, ws.height
}

func (ws *waylandSession) listDisplays() []protocol.DisplayInfo {
	w, h := ws.dims()
	return []protocol.DisplayInfo{{
		DisplayID: waylandDisplayID,
		Name:      "Wayland 屏幕 " + ws.name,
		Main:      true,
		Bounds:    protocol.Rect{Width: float64(w), Height: float64(h)},
	}}
}

func (ws *waylandSession) captureJPEG(maxW, quality int) ([]byte, int, int, uint64, error) {
	if quality <= 0 {
		quality = 75
	}
	quality = min(100, max(1, quality))
	var raw []byte
	var isJPEG bool
	switch ws.captureTool {
	case "grim":
		out, err := exec.Command("grim", "-t", "jpeg", "-q", strconv.Itoa(quality), "-").Output()
		if err != nil {
			return nil, 0, 0, 0, fmt.Errorf("grim 截图失败: %w", err)
		}
		raw, isJPEG = out, true
	default:
		tmp, err := os.CreateTemp("", "anyremote-wl-*.jpg")
		if err != nil {
			return nil, 0, 0, 0, err
		}
		tmpPath := tmp.Name()
		_ = tmp.Close()
		defer os.Remove(tmpPath)
		var cmd *exec.Cmd
		if ws.captureTool == "spectacle" {
			cmd = exec.Command("spectacle", "-b", "-n", "-f", "-o", tmpPath)
		} else {
			cmd = exec.Command("gnome-screenshot", "-f", tmpPath)
		}
		if err := cmd.Run(); err != nil {
			return nil, 0, 0, 0, fmt.Errorf("%s 截图失败: %w", ws.captureTool, err)
		}
		b, err := os.ReadFile(tmpPath)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		raw = b
		isJPEG = bytes.HasPrefix(b, []byte{0xff, 0xd8})
	}
	sum := maphash.Bytes(pictureSeed, raw)
	var img image.Image
	var err error
	if isJPEG {
		cfg, cfgErr := jpeg.DecodeConfig(bytes.NewReader(raw))
		if cfgErr == nil && cfg.Width > 0 && cfg.Height > 0 {
			ws.sizeMu.Lock()
			ws.width, ws.height = cfg.Width, cfg.Height
			ws.sizeMu.Unlock()
			if maxW <= 0 || cfg.Width <= maxW {
				return raw, cfg.Width, cfg.Height, sum, nil
			}
		}
		img, err = jpeg.Decode(bytes.NewReader(raw))
	} else {
		img, _, err = image.Decode(bytes.NewReader(raw))
	}
	if err != nil {
		return nil, 0, 0, 0, err
	}
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	ws.sizeMu.Lock()
	ws.width, ws.height = sw, sh
	ws.sizeMu.Unlock()
	dw, dh := fitWidth(sw, sh, maxW)
	if dw != sw || dh != sh {
		dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
		img = dst
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, 0, 0, 0, err
	}
	return out.Bytes(), dw, dh, sum, nil
}

func (ws *waylandSession) startStream(ctx context.Context, opts StreamOptions, onFrame func(CapturedFrame)) (StreamController, error) {
	ctrl := &x11StreamCtrl{opts: normalizeX11Stream(opts)}
	go func() {
		var seq, lastSum uint64
		var lastSent time.Time
		for {
			o := ctrl.get()
			start := time.Now()
			data, w, h, sum, err := ws.captureJPEG(o.MaxWidth, o.Quality)
			if err == nil && (sum != lastSum || time.Since(lastSent) >= 2*time.Second) {
				lastSum, lastSent = sum, time.Now()
				seq++
				onFrame(CapturedFrame{
					Seq:         seq,
					WindowID:    opts.WindowID,
					Width:       uint32(w),
					Height:      uint32(h),
					TimestampUs: uint64(time.Now().UnixMicro()),
					Codec:       protocol.CodecJPEG,
					Data:        data,
				})
			}
			wait := time.Second/time.Duration(o.MaxFPS) - time.Since(start)
			if err != nil {
				wait = 500 * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(max(wait, time.Millisecond)):
			}
		}
	}()
	return ctrl, nil
}

func (ws *waylandSession) readClipboard(lastChange int64) (string, int64, bool) {
	if ws.wlPaste == "" {
		return "", lastChange, false
	}
	out, err := exec.Command(ws.wlPaste, "--no-newline").Output()
	if err != nil {
		return "", ws.clipChanges.Load(), false
	}
	text := string(out)
	ws.clipMu.Lock()
	defer ws.clipMu.Unlock()
	if text == ws.ownClip || text == ws.lastClip {
		return "", ws.clipChanges.Load(), false
	}
	ws.lastClip = text
	return text, ws.clipChanges.Add(1), true
}

func (ws *waylandSession) writeClipboard(text string) error {
	if ws.wlCopy == "" {
		return errors.New("Wayland 剪贴板需要安装 wl-clipboard")
	}
	ws.clipMu.Lock()
	ws.ownClip, ws.lastClip = text, text
	ws.clipMu.Unlock()
	cmd := exec.Command(ws.wlCopy)
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

func (ws *waylandSession) writeClipboardMime(mime string, data []byte) error {
	if ws.wlCopy == "" {
		return errors.New("Wayland 剪贴板需要安装 wl-clipboard")
	}
	cmd := exec.Command(ws.wlCopy, "--type", mime)
	cmd.Stdin = bytes.NewReader(data)
	return cmd.Run()
}

func (ws *waylandSession) readClipboardImage(lastChange int64) ([]byte, int64, bool) {
	if ws.wlPaste == "" {
		return nil, lastChange, false
	}
	typesOut, err := exec.Command(ws.wlPaste, "--list-types").Output()
	if err != nil || !strings.Contains(string(typesOut), "image/png") {
		return nil, ws.clipChanges.Load(), false
	}
	out, err := exec.Command(ws.wlPaste, "--type", "image/png").Output()
	if err != nil || !isPNGBytes(out) {
		return nil, ws.clipChanges.Load(), false
	}
	h := hashBytes(out)
	ws.clipMu.Lock()
	same := h == ws.lastImgHash || h == ws.ownImgHash
	if !same {
		ws.lastImgHash = h
	}
	ws.clipMu.Unlock()
	if same {
		return nil, ws.clipChanges.Load(), false
	}
	return out, ws.clipChanges.Add(1), true
}

func (ws *waylandSession) writeClipboardImage(pngData []byte) error {
	if ws.wlCopy == "" {
		return errors.New("Wayland 剪贴板需要安装 wl-clipboard")
	}
	h := hashBytes(pngData)
	ws.clipMu.Lock()
	ws.ownImgHash, ws.lastImgHash = h, h
	ws.clipMu.Unlock()
	return ws.writeClipboardMime("image/png", pngData)
}

func (ws *waylandSession) injectInput(ev protocol.InputEvent) error {
	if !ws.hasInput() {
		return errors.New("Wayland 键鼠模拟需要安装 ydotool 或 wtype")
	}
	w, h := ws.dims()
	rx, ry := math.Min(1, math.Max(0, ev.RX)), math.Min(1, math.Max(0, ev.RY))
	px := min(max(0, int(rx*float64(w))), max(0, w-1))
	py := min(max(0, int(ry*float64(h))), max(0, h-1))

	switch ev.Kind {
	case protocol.InputMouseMove, protocol.InputMouseDrag:
		if ws.ydotool != "" {
			return exec.Command(ws.ydotool, "mousemove", "--absolute", "-x", strconv.Itoa(px), "-y", strconv.Itoa(py)).Run()
		}
	case protocol.InputMouseDown:
		if ws.ydotool != "" {
			_ = exec.Command(ws.ydotool, "mousemove", "--absolute", "-x", strconv.Itoa(px), "-y", strconv.Itoa(py)).Run()
			btn := "0x40" // left down
			if ev.Button == 1 {
				btn = "0x41"
			} else if ev.Button == 2 {
				btn = "0x42"
			}
			return exec.Command(ws.ydotool, "click", btn).Run()
		}
	case protocol.InputMouseUp:
		if ws.ydotool != "" {
			btn := "0x80" // left up
			if ev.Button == 1 {
				btn = "0x81"
			} else if ev.Button == 2 {
				btn = "0x82"
			}
			return exec.Command(ws.ydotool, "click", btn).Run()
		}
	case protocol.InputIMEText:
		if ev.Text != "" {
			if ws.wtype != "" {
				if err := exec.Command(ws.wtype, "--", ev.Text).Run(); err != nil {
					return err
				}
			} else if ws.ydotool != "" {
				if err := exec.Command(ws.ydotool, "type", "--", ev.Text).Run(); err != nil {
					return err
				}
			}
		}
		if ev.Submit == protocol.SubmitEnter && ws.wtype != "" {
			return exec.Command(ws.wtype, "-k", "Return").Run()
		}
	case protocol.InputKeyShortcut, protocol.InputKeyDown:
		if ws.wtype != "" && ev.Key != "" {
			var args []string
			for _, m := range ev.Modifiers {
				switch strings.ToLower(m) {
				case "cmd", "command", "ctrl", "control":
					args = append(args, "-M", "ctrl")
				case "shift":
					args = append(args, "-M", "shift")
				case "alt", "option":
					args = append(args, "-M", "alt")
				case "super", "meta", "win":
					args = append(args, "-M", "logo")
				}
			}
			args = append(args, "-k", ev.Key)
			return exec.Command(ws.wtype, args...).Run()
		}
	}
	return nil
}
