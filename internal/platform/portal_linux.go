//go:build linux && !android

package platform

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"

	"anyremote/internal/protocol"
)

const (
	portalName                    = "org.freedesktop.portal.Desktop"
	portalRoot    dbus.ObjectPath = "/org/freedesktop/portal/desktop"
	remoteDesktop                 = "org.freedesktop.portal.RemoteDesktop"
	screenCast                    = "org.freedesktop.portal.ScreenCast"
)

type portalOptions = map[string]dbus.Variant
type portalSource struct {
	ID         uint32
	Properties portalOptions
}
type portalStream struct {
	bus           *dbus.Conn
	session       dbus.ObjectPath
	source        portalSource
	clipboard     bool
	devices       uint32
	ready         atomic.Bool
	width, height int
	cancel        context.CancelFunc
	carry         [2]float64
	virtualLayout []virtualOutput
}

// Probe capabilities only. A thumbnail, host discovery or app startup must
// never open a consent dialog or start a screen-sharing session.
func portalAvailable() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		return false
	}
	if _, err := exec.LookPath("gst-launch-1.0"); err != nil {
		return false
	}
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer bus.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, iface := range []string{remoteDesktop, screenCast} {
		var v dbus.Variant
		if err := bus.Object(portalName, portalRoot).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, iface, "version").Store(&v); err != nil {
			return false
		}
	}
	return true
}

func (p *portalStream) authorize(ctx context.Context, cursor, requestClip bool) (*os.File, error) {
	obj := p.bus.Object(portalName, portalRoot)
	signals := make(chan *dbus.Signal, 8)
	p.bus.Signal(signals)
	defer p.bus.RemoveSignal(signals)
	if err := p.bus.AddMatchSignalContext(ctx, dbus.WithMatchSender(portalName), dbus.WithMatchInterface("org.freedesktop.portal.Request"), dbus.WithMatchMember("Response")); err != nil {
		return nil, err
	}
	// Requests have separate handles. Subscribe before the call so an immediate
	// reply cannot race registration. Each stream owns a private bus connection.
	request := func(method string, args ...any) (portalOptions, error) {
		opts := args[len(args)-1].(portalOptions)
		opts["handle_token"] = dbus.MakeVariant("snowremote_" + strconv.FormatInt(time.Now().UnixNano(), 16))
		var path dbus.ObjectPath
		if err := obj.CallWithContext(ctx, method, 0, args...).Store(&path); err != nil {
			return nil, err
		}
		for {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case sig := <-signals:
				if sig == nil {
					return nil, io.EOF
				}
				if sig.Path != path || sig.Name != "org.freedesktop.portal.Request.Response" {
					continue
				}
				var status uint32
				var result portalOptions
				if err := dbus.Store(sig.Body, &status, &result); err != nil {
					return nil, err
				}
				if status != 0 {
					return nil, fmt.Errorf("被控端未允许共享桌面（%d）", status)
				}
				return result, nil
			}
		}
	}
	result, err := request(remoteDesktop+".CreateSession", portalOptions{"session_handle_token": dbus.MakeVariant("snowremote")})
	if err != nil {
		return nil, err
	}
	handle, _ := result["session_handle"].Value().(string)
	p.session = dbus.ObjectPath(handle)
	if !p.session.IsValid() {
		return nil, errors.New("无效的远程桌面会话")
	}
	if _, err = request(remoteDesktop+".SelectDevices", p.session, portalOptions{"types": dbus.MakeVariant(uint32(3))}); err != nil {
		return nil, err
	}
	options := portalOptions{"types": dbus.MakeVariant(uint32(1))}
	if cursor {
		options["cursor_mode"] = dbus.MakeVariant(uint32(2))
	}
	if _, err = request(screenCast+".SelectSources", p.session, options); err != nil {
		return nil, err
	}
	if requestClip && obj.CallWithContext(ctx, portalClipboard+".RequestClipboard", 0, p.session, portalOptions{}).Err == nil {
		if err := p.bus.AddMatchSignalContext(ctx, dbus.WithMatchSender(portalName), dbus.WithMatchInterface(portalClipboard), dbus.WithMatchMember("SelectionTransfer")); err != nil {
			return nil, err
		}
	}
	result, err = request(remoteDesktop+".Start", p.session, "", portalOptions{})
	if err != nil {
		return nil, err
	}
	var streams []portalSource
	if streamsValue, ok := result["streams"]; !ok || streamsValue.Store(&streams) != nil || len(streams) != 1 {
		return nil, errors.New("请在被控端选择一个屏幕")
	}
	p.clipboard, _ = result["clipboard_enabled"].Value().(bool)
	p.clipboard = p.clipboard && requestClip
	p.source = streams[0]
	if p.source.ID == 0 || p.source.ID == ^uint32(0) {
		return nil, errors.New("桌面门户未提供可用的视频流，请检查 PipeWire 和桌面合成器（KDE 需要 OpenGL）")
	}
	p.devices, _ = result["devices"].Value().(uint32)
	for _, key := range []string{"logical_size", "size"} {
		var size struct{ W, H int32 }
		if v, ok := p.source.Properties[key]; ok && v.Store(&size) == nil && size.W > 0 && size.H > 0 {
			p.width, p.height = int(size.W), int(size.H)
			break
		}
	}
	var fd dbus.UnixFD
	if err = obj.CallWithContext(ctx, screenCast+".OpenPipeWireRemote", 0, p.session, portalOptions{}).Store(&fd); err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "pipewire"), nil
}

func (p *portalStream) close() {
	p.ready.Store(false)
	p.cancel()
	// Closing this private connection releases all associated portal requests
	// and the session, including a prompt still waiting for local consent.
	if p.bus != nil {
		p.bus.Close()
	}
}

func (ws *waylandSession) startPortal(parent context.Context, opts StreamOptions, send func(CapturedFrame)) (StreamController, error) {
	ctx, cancel := context.WithCancel(parent)
	p := &portalStream{cancel: cancel}
	if !ws.active.CompareAndSwap(nil, p) {
		cancel()
		return nil, errors.New("已有远程桌面共享会话")
	}
	cleanup := func() { p.close(); ws.active.CompareAndSwap(p, nil) }
	started := false
	defer func() {
		if !started {
			cleanup()
		}
	}()
	var err error
	p.bus, err = dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	consent, stop := context.WithTimeout(ctx, 90*time.Second)
	defer stop()
	file, err := p.authorize(consent, opts.ShowCursor, !ws.kde && ws.wlPaste != "" && ws.wlCopy != "")
	if err != nil {
		return nil, fmt.Errorf("Wayland 桌面共享失败: %w", err)
	}
	defer file.Close()
	// Stop capture and input immediately when the user revokes the portal.
	closed := make(chan *dbus.Signal, 1)
	p.bus.Signal(closed)
	if err = p.bus.AddMatchSignalContext(ctx, dbus.WithMatchSender(portalName), dbus.WithMatchObjectPath(p.session), dbus.WithMatchInterface("org.freedesktop.portal.Session"), dbus.WithMatchMember("Closed")); err != nil {
		return nil, err
	}
	go func() {
		for {
			select {
			case sig := <-closed:
				if sig == nil || sig.Name == "org.freedesktop.portal.Session.Closed" {
					cancel()
					return
				}
			case <-p.bus.Context().Done():
				cancel()
				return
			case <-ctx.Done():
				return
			}
		}
	}()
	if ws.kde && p.virtualDesktop(ctx) {
		tool, e := exec.LookPath("spectacle")
		if e == nil {
			// KWin's virtual backend can publish a PipeWire node without ever
			// announcing output damage. Require the whole virtual desktop to match the grant.
			fallback := &waylandSession{captureTool: tool, virtualGrant: p}
			ctrl, e := fallback.startStream(ctx, opts, func(frame CapturedFrame) {
				if ctx.Err() == nil {
					send(frame)
				}
			})
			if e != nil {
				return nil, e
			}
			ws.sizeMu.Lock()
			ws.width, ws.height = p.width, p.height
			ws.sizeMu.Unlock()
			p.ready.Store(true)
			started = true
			go func() { <-ctx.Done(); cleanup() }()
			return ctrl, nil
		}
	}

	// Only the portal-authorized PipeWire remote is inherited as fd 3.
	target := "path=" + strconv.FormatUint(uint64(p.source.ID), 10)
	if serial, ok := p.source.Properties["pipewire-serial"].Value().(uint64); ok {
		target = "target-object=" + strconv.FormatUint(serial, 10)
	}
	cmd := exec.CommandContext(ctx, "gst-launch-1.0", "-q", "pipewiresrc", "fd=3", target, "do-timestamp=true", "keepalive-time=1000", "!", "videoconvert", "!", "video/x-raw,format=I420", "!", "jpegenc", "quality="+strconv.Itoa(opts.Quality), "!", "fdsink", "fd=1", "sync=false")
	cmd.ExtraFiles = []*os.File{file}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}

	if err = cmd.Start(); err != nil {
		return nil, err
	}
	reader := bufio.NewReaderSize(out, 65536)
	timer := time.AfterFunc(10*time.Second, cancel)
	data, err := readPortalJPEG(reader)
	timer.Stop()
	if err != nil {
		cancel()
		cmd.Wait()
		return nil, fmt.Errorf("PipeWire 没有返回画面，请检查 GStreamer 的 PipeWire 和 JPEG 插件: %w", err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		cancel()
		cmd.Wait()
		return nil, err
	}
	if p.width == 0 {
		p.width, p.height = cfg.Width, cfg.Height
	}
	ws.sizeMu.Lock()
	ws.width, ws.height = p.width, p.height
	ws.sizeMu.Unlock()
	ctrl := &x11StreamCtrl{opts: opts}
	p.ready.Store(true)
	started = true
	go func() {
		defer cleanup()
		defer cmd.Wait()
		defer cancel()
		// PipeWire pixels can differ from logical portal coordinates at HiDPI.
		encoder := &waylandSession{}
		var last time.Time
		var seq uint64
		for ctx.Err() == nil && err == nil {
			o := ctrl.get()
			if time.Since(last) >= time.Second/time.Duration(o.MaxFPS) || ctrl.takeKeyframe() {
				last = time.Now()
				jpegData, w, h, _, e := encoder.encodeCapture(data, true, o.MaxWidth, o.Quality)
				if e == nil && ctx.Err() == nil {
					seq++
					send(CapturedFrame{Seq: seq, WindowID: o.WindowID, Width: uint32(w), Height: uint32(h), TimestampUs: uint64(last.UnixMicro()), Codec: protocol.CodecJPEG, Data: jpegData})
				}
			}
			data, err = readPortalJPEG(reader)
		}
	}()
	return ctrl, nil
}

// jpegenc produces concatenated JFIF frames with no embedded thumbnails.
func readPortalJPEG(r *bufio.Reader) ([]byte, error) {
	var data []byte
	for len(data) < 32<<20 {
		b, err := r.ReadSlice(0xd9)
		data = append(data, b...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(data) >= 2 && data[len(data)-2] == 0xff {
			return data, nil
		}
	}
	return nil, errors.New("Wayland 画面过大")
}

func (p *portalStream) input(ev protocol.InputEvent, ws *waylandSession) error {
	if p == nil || !p.ready.Load() {
		return errors.New("请在被控端允许远程桌面共享")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	notify := func(method string, args ...any) error {
		return p.bus.Object(portalName, portalRoot).CallWithContext(ctx, remoteDesktop+".Notify"+method, 0, append([]any{p.session, portalOptions{}}, args...)...).Err
	}
	switch ev.Kind {
	case protocol.InputMouseMove, protocol.InputMouseDown, protocol.InputMouseUp, protocol.InputMouseDrag, protocol.InputMouseScroll:
		if p.devices&2 == 0 {
			return errors.New("被控端未授权鼠标控制")
		}
		pos := func(r float64, size int) float64 { return max(0, min(float64(size-1), math.Floor(r*float64(size)))) }
		if err := notify("PointerMotionAbsolute", p.source.ID, pos(ev.RX, p.width), pos(ev.RY, p.height)); err != nil {
			return err
		}
		switch ev.Kind {
		case protocol.InputMouseDown, protocol.InputMouseUp:
			var state uint32
			if ev.Kind == protocol.InputMouseDown {
				state = 1
			}
			return notify("PointerButton", int32(0x110+min(2, max(0, ev.Button))), state)
		case protocol.InputMouseScroll:
			if !ws.kde {
				if err := notify("PointerAxis", -ev.DeltaX, -ev.DeltaY); err != nil {
					return err
				}
				return p.bus.Object(portalName, portalRoot).CallWithContext(ctx, remoteDesktop+".NotifyPointerAxis", 0, p.session, portalOptions{"finish": dbus.MakeVariant(true)}, 0.0, 0.0).Err
			}
			for axis, v := range []float64{ev.DeltaY, ev.DeltaX} {
				n, carry := x11WheelClicks(-v, p.carry[axis])
				p.carry[axis] = carry
				if n != 0 {
					if err := notify("PointerAxisDiscrete", uint32(axis), int32(n)); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if p.devices&1 == 0 {
		return errors.New("被控端未授权键盘控制")
	}
	key := func(sym, state uint32) error { return notify("KeyboardKeysym", int32(sym), state) }
	tap := func(sym uint32) error {
		if sym == 0 {
			return errors.New("不支持此按键")
		}
		if err := key(sym, 1); err != nil {
			return err
		}
		return key(sym, 0)
	}
	switch ev.Kind {
	case protocol.InputIMEText:
		if (ws.kde || p.clipboard) && strings.IndexFunc(ev.Text, func(r rune) bool { return r > 127 }) >= 0 {
			err := ws.pastePortalText(p, ev.Text, func() error {
				if err := key(xkControlL, 1); err != nil {
					return err
				}
				defer key(xkControlL, 0)
				return tap('v')
			})
			if err != nil {
				return err
			}
		} else {
			for _, r := range ev.Text {
				sym := x11KeysymForRune(r)

				if err := tap(sym); err != nil {
					return err
				}
				// Mutter remaps a spare key for a Unicode keysym. Give the client time to
				// consume that map before the next character replaces it.
				if r > 127 {
					time.Sleep(15 * time.Millisecond)
				}
			}
		}
		switch ev.Submit {
		case protocol.SubmitEnter, protocol.SubmitCmdEnter:
			if ev.Submit == protocol.SubmitCmdEnter {
				if err := key(xkControlL, 1); err != nil {
					return err
				}
				defer key(xkControlL, 0)
			}
			return tap(xkReturn)
		}
	case protocol.InputKeyDown, protocol.InputKeyShortcut, protocol.InputKeyUp:
		if ev.Key == "" {
			ev.Key = macKeyNames[ev.KeyCode]
		}
		sym, ok := x11KeysymForName(ev.Key)
		if !ok {
			return fmt.Errorf("不支持的按键 %q", ev.Key)
		}
		if ev.Kind == protocol.InputKeyUp {
			return key(sym, 0)
		}
		for _, m := range x11ModifierKeysyms(ev.Modifiers) {
			if err := key(m, 1); err != nil {
				return err
			}
			defer key(m, 0)
		}
		if ev.Kind == protocol.InputKeyDown {
			return key(sym, 1)
		}
		return tap(sym)
	default:
		return fmt.Errorf("不支持的输入类型 %q", ev.Kind)
	}
	return nil
}

type virtualOutput struct {
	name   string
	bounds image.Rectangle
}

// Called synchronously at startup and then only by the capture loop.
func (p *portalStream) virtualDesktop(ctx context.Context) bool {
	if p.width <= 0 || p.height <= 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "kscreen-doctor", "-j").Output()
	if err != nil {
		return false
	}
	var config struct {
		Outputs []struct {
			Name               string
			Enabled, Connected bool
			Pos                *struct{ X, Y int }
			Size               struct{ Width, Height int }
			Scale              float64
		}
	}
	if json.Unmarshal(out, &config) != nil || len(config.Outputs) == 0 {
		return false
	}
	// A single workspace stream can cover multiple virtual outputs. Never use
	// a desktop-wide screenshot for a grant covering just one of them.
	var desktop image.Rectangle
	var layout []virtualOutput
	for _, o := range config.Outputs {
		if !o.Enabled || !o.Connected || !strings.HasPrefix(o.Name, "Virtual-") {
			return false
		}
		if o.Pos == nil || o.Pos.X < 0 || o.Pos.Y < 0 || o.Scale != 1 || o.Size.Width <= 0 || o.Size.Height <= 0 {
			return false
		}
		bounds := image.Rect(o.Pos.X, o.Pos.Y, o.Pos.X+o.Size.Width, o.Pos.Y+o.Size.Height)
		for _, other := range layout {
			if bounds.Overlaps(other.bounds) {
				return false
			}
		}
		layout = append(layout, virtualOutput{o.Name, bounds})
		desktop = desktop.Union(bounds)
	}
	if desktop != image.Rect(0, 0, p.width, p.height) {
		return false
	}
	if p.virtualLayout == nil {
		p.virtualLayout = layout
	}
	return slices.Equal(p.virtualLayout, layout)
}
