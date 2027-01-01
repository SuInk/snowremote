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
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/image/draw"

	"anyremote/internal/protocol"
)

const waylandDisplayID = protocol.DisplayStreamFlag | 1

// waylandSession provides pure-Wayland desktop streaming, clipboard, and input when capture works
// and standard Wayland desktop tools (grim / spectacle / gnome-screenshot, wl-clipboard, ydotool/wtype) exist.
type waylandSession struct {
	kde          bool
	portal       bool
	virtualGrant *portalStream
	active       atomic.Pointer[portalStream]
	pointer      *wlPointer
	grimPNG      bool
	name         string
	captureTool  string // "grim", "spectacle", "gnome-screenshot"
	wlCopy       string
	wlPaste      string
	ydotool      string
	wtype        string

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
	for _, desktop := range strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":") {
		if (strings.EqualFold(desktop, "GNOME") || strings.EqualFold(desktop, "KDE")) && portalAvailable() {
			// The portal reveals the selected monitor and its size only after consent.
			ws := &waylandSession{name: waylandDisplay, captureTool: "RemoteDesktop portal", portal: true, kde: strings.EqualFold(desktop, "KDE"), width: 1280, height: 720}
			ws.wlCopy, _ = exec.LookPath("wl-copy")
			ws.wlPaste, _ = exec.LookPath("wl-paste")
			return ws
		}
	}
	for _, tool := range []string{"grim", "spectacle", "gnome-screenshot"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			continue
		}
		ws := &waylandSession{name: waylandDisplay, captureTool: path}
		// Installing grim does not imply compositor support or JPEG support.
		if _, _, _, _, err = ws.captureJPEG(0, 70, false); err != nil {
			if tool != "grim" {
				continue
			}
			ws.grimPNG = true
			if _, _, _, _, err = ws.captureJPEG(0, 70, false); err != nil {
				continue
			}
		}
		ws.wlCopy, _ = exec.LookPath("wl-copy")
		ws.wlPaste, _ = exec.LookPath("wl-paste")
		ws.ydotool, _ = exec.LookPath("ydotool")
		var keyboard bool
		ws.pointer, keyboard = openWLPointer(waylandDisplay)
		if keyboard {
			ws.wtype, _ = exec.LookPath("wtype")
		}
		return ws
	}
	return nil
}

func (ws *waylandSession) hasInput() bool {
	if ws.portal {
		p := ws.active.Load()
		return p != nil && p.ready.Load() && p.devices&3 == 3
	}
	return ws.ydotool != "" || (ws.wtype != "" && ws.pointer != nil)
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

func (ws *waylandSession) captureJPEG(maxW, quality int, cursor bool) ([]byte, int, int, uint64, error) {
	if ws.portal {
		return nil, 0, 0, 0, errors.New("连接后由被控端选择共享屏幕")
	}
	if quality <= 0 {
		quality = 75
	}
	quality = min(100, max(1, quality))
	var raw []byte
	var isJPEG bool
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tool := filepath.Base(ws.captureTool)
	switch tool {
	case "grim":
		args := []string{"-t", "jpeg", "-q", strconv.Itoa(quality), "-"}
		if ws.grimPNG {
			args = []string{"-t", "png", "-l", "0", "-"}
		}
		if cursor {
			args = append([]string{"-c"}, args...)
		}
		out, err := exec.CommandContext(ctx, ws.captureTool, args...).Output()
		if err != nil {
			return nil, 0, 0, 0, fmt.Errorf("grim 截图失败: %w", err)
		}
		raw, isJPEG = out, !ws.grimPNG
	default:
		tmp, err := os.CreateTemp("", "snowremote-wl-*.jpg")
		if err != nil {
			return nil, 0, 0, 0, err
		}
		tmpPath := tmp.Name()
		_ = tmp.Close()
		defer os.Remove(tmpPath)
		var cmd *exec.Cmd
		if tool == "spectacle" {
			cmd = exec.CommandContext(ctx, ws.captureTool, "-b", "-n", "-f", "-o", tmpPath)
		} else {
			cmd = exec.CommandContext(ctx, ws.captureTool, "-f", tmpPath)
		}
		if err := cmd.Run(); err != nil {
			return nil, 0, 0, 0, fmt.Errorf("%s 截图失败: %w", ws.captureTool, err)
		}
		b, err := os.ReadFile(tmpPath)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		if grant := ws.virtualGrant; grant != nil {
			cfg, _, e := image.DecodeConfig(bytes.NewReader(b))
			if e != nil || cfg.Width != grant.width || cfg.Height != grant.height || !grant.virtualDesktop(ctx) {
				grant.cancel()
				return nil, 0, 0, 0, errors.New("桌面布局已改变，请重新授权共享")
			}
		}
		raw = b
		isJPEG = bytes.HasPrefix(b, []byte{0xff, 0xd8})
	}
	return ws.encodeCapture(raw, isJPEG, maxW, quality)
}

func (ws *waylandSession) encodeCapture(raw []byte, isJPEG bool, maxW, quality int) ([]byte, int, int, uint64, error) {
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
	if opts.WindowID != waylandDisplayID {
		return nil, errors.New("Wayland 只支持整屏串流")
	}
	opts = normalizeX11Stream(opts)
	if ws.portal {
		return ws.startPortal(ctx, opts, onFrame)
	}
	// Fail the stream request if capture disappeared after the startup probe.
	data, w, h, sum, err := ws.captureJPEG(opts.MaxWidth, opts.Quality, opts.ShowCursor)
	if err != nil {
		return nil, fmt.Errorf("Wayland 无法采集屏幕: %w", err)
	}
	ctrl := &x11StreamCtrl{opts: opts}
	go func() {
		var seq, lastSum uint64
		var lastSent time.Time
		start := time.Now()
		for ctx.Err() == nil {
			o := ctrl.get()
			if err == nil && (ctrl.takeKeyframe() || sum != lastSum || time.Since(lastSent) >= 2*time.Second) {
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
			start = time.Now()
			o = ctrl.get()
			data, w, h, sum, err = ws.captureJPEG(o.MaxWidth, o.Quality, o.ShowCursor)
		}
	}()
	return ctrl, nil
}

func (ws *waylandSession) readClipboard(lastChange int64) (string, int64, bool) {
	// wl-paste needs a focus-stealing surface on Mutter. Do not poll it.
	if ws.wlPaste == "" || (ws.portal && !ws.kde) {
		return "", lastChange, false
	}
	ws.clipMu.Lock()
	defer ws.clipMu.Unlock()
	out, err := exec.Command(ws.wlPaste, "--no-newline").Output()
	if err != nil {
		return "", ws.clipChanges.Load(), false
	}
	text := string(out)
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
	// wl-paste needs a focus-stealing surface on Mutter. Do not poll it.
	if ws.wlPaste == "" || (ws.portal && !ws.kde) {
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
	if ws.portal {
		return ws.active.Load().input(ev, ws)
	}
	switch ev.Kind {
	case protocol.InputMouseMove, protocol.InputMouseDrag, protocol.InputMouseDown, protocol.InputMouseUp, protocol.InputMouseScroll:
		w, h := ws.dims()
		px := min(max(0, int(math.Min(1, ev.RX)*float64(w))), w-1)
		py := min(max(0, int(math.Min(1, ev.RY)*float64(h))), h-1)
		if ws.pointer != nil {
			return ws.pointer.send(ev, px, py, w, h)
		}
		if ws.ydotool == "" || ev.Kind == protocol.InputMouseScroll {
			return errors.New("Wayland 无可用的虚拟指针")
		}
		if ev.Kind != protocol.InputMouseUp {
			if err := exec.Command(ws.ydotool, "mousemove", "--absolute", "-x", strconv.Itoa(px), "-y", strconv.Itoa(py)).Run(); err != nil {
				return err
			}
		}
		if ev.Kind == protocol.InputMouseDown || ev.Kind == protocol.InputMouseUp {
			state := 0x40
			if ev.Kind == protocol.InputMouseUp {
				state = 0x80
			}
			return exec.Command(ws.ydotool, "click", fmt.Sprintf("0x%x", state+min(2, max(0, ev.Button)))).Run()
		}
	case protocol.InputKeyUp:
		return nil // wtype releases each key itself
	case protocol.InputIMEText:
		if ws.wtype == "" && ws.ydotool == "" {
			return errors.New("Wayland 无可用的虚拟键盘")
		}
		if ev.Text != "" {
			if ws.wtype != "" {
				if err := ws.typeKeys("--", ev.Text); err != nil {
					return err
				}
			} else if ws.ydotool != "" {
				if err := exec.Command(ws.ydotool, "type", "--", ev.Text).Run(); err != nil {
					return err
				}
			}
		}
		if ev.Submit == protocol.SubmitCmdEnter && ws.wtype != "" {
			return ws.typeKeys("-M", "ctrl", "-k", "Return")
		}
		if ev.Submit == protocol.SubmitEnter && ws.wtype != "" {
			return ws.typeKeys("-k", "Return")
		}
	case protocol.InputKeyShortcut, protocol.InputKeyDown:
		if ev.Key == "" {
			ev.Key = macKeyNames[ev.KeyCode]
		}
		if ws.wtype == "" || ev.Key == "" {
			return errors.New("Wayland 无法发送该按键")
		}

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
		args = append(args, "-k", waylandKey(ev.Key))
		return ws.typeKeys(args...)
	default:
		return fmt.Errorf("不支持的输入类型 %q", ev.Kind)
	}
	return nil
}

// On a seat without a physical keyboard the GTK client must bind the
// newly announced keyboard before wtype sends its first key.
func (ws *waylandSession) typeKeys(args ...string) error {
	return exec.Command(ws.wtype, append([]string{"-s", "100"}, args...)...).Run()
}
func waylandKey(key string) string {
	switch strings.ToLower(key) {
	case "enter", "return":
		return "Return"
	case "backspace":
		return "BackSpace"
	case "escape", "esc":
		return "Escape"
	case "tab":
		return "Tab"
	case "left", "arrowleft":
		return "Left"
	case "right", "arrowright":
		return "Right"
	case "up", "arrowup":
		return "Up"
	case "down", "arrowdown":
		return "Down"
	case "delete", "forwarddelete":
		return "Delete"
	case "pageup":
		return "Page_Up"
	case "pagedown":
		return "Page_Down"
	case "home":
		return "Home"
	case "end":
		return "End"
	}
	return key
}
