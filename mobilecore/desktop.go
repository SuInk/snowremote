package mobilecore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/image/draw"

	"anyremote/internal/protocol"
	"anyremote/internal/rdpconn"
	"anyremote/internal/sshconn"
	"anyremote/internal/tailnet"
	"anyremote/internal/vncconn"
)

// Remote desktops: computers that don't run AnyRemote, shown whole over VNC (macOS Screen Sharing,
// x11vnc, TigerVNC, a Raspberry Pi) and RDP (Windows). They are servers in the SSH list with kind "vnc"
// or "rdp", their passwords kept the same way. One remote desktop is open at a time.

// DesktopSink takes a remote desktop's pictures, JPEG, the newest only, on a goroutine of the core's
// own, and hears when the desktop closes (message says why, "" when CloseDesktop closed it).
type DesktopSink interface {
	OnDesktopFrame(width, height int, seq int64, jpeg []byte)
	OnDesktopClosed(message string)
}

// desktopSession is one protocol's open desktop.
type desktopSession interface {
	Size() (w, h int)
	Snapshot(f func(*image.RGBA))
	Input(ev protocol.InputEvent)
	Close() error
}

// deskMaxWidth is the widest picture sent to the phone; wider screens are scaled down.
const deskMaxWidth = 1920

// deskInterval is the shortest time between pictures (15 a second).
const deskInterval = 66 * time.Millisecond

// OpenDesktop connects to the VNC or RDP server id and shows its screen through sink, closing the
// remote desktop open before. password is the server's (or "": the one remembered, if any), remember
// keeps it once it signs in. It blocks until connected or refused (call it off the main thread) and
// returns JSON {ok, code, message, width, height}: code "need-password", "auth" or "error", like
// OpenSSH's.
func (c *Core) OpenDesktop(id, password string, remember bool, sink DesktopSink) string {
	type result struct {
		OK      bool   `json:"ok"`
		Code    string `json:"code,omitempty"`
		Message string `json:"message,omitempty"`
		Width   int    `json:"width,omitempty"`
		Height  int    `json:"height,omitempty"`
	}
	res := func(r result) string { b, _ := json.Marshal(r); return string(b) }
	st, err := c.sshStore()
	if err != nil {
		return res(result{Code: "error", Message: err.Error()})
	}
	h, ok := st.Host(id)
	if !ok {
		return res(result{Code: "error", Message: "没有这台服务器"})
	}
	if password == "" {
		password, _ = st.Password(h.ID)
	}
	c.CloseDesktop()
	c.deskMu.Lock()
	c.deskGen++
	gen := c.deskGen
	c.deskMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var s desktopSession
	var run func(onUpdate func()) error
	switch h.Proto() {
	case sshconn.KindVNC:
		v, err := vncconn.Dial(ctx, tailnet.DialContext, h.HostPort(), vncconn.Options{User: h.User, Password: password})
		if err != nil {
			switch {
			case errors.Is(err, vncconn.ErrNeedPassword):
				return res(result{Code: "need-password", Message: "输入 " + h.Label() + " 的密码"})
			case errors.Is(err, vncconn.ErrAuth):
				msg := "密码不对"
				if h.User != "" {
					msg = "用户名或密码不对"
				}
				return res(result{Code: "auth", Message: msg})
			case errors.Is(err, vncconn.ErrNoSecurity):
				return res(result{Code: "error", Message: h.Label() + " 要求的登录方式还不支持"})
			}
			return res(result{Code: "error", Message: "连不上 " + h.Target() + "：" + err.Error()})
		}
		vs := &vncDesktop{v: v}
		s = vs
		run = func(onUpdate func()) error { return v.Run(func(image.Rectangle) { onUpdate() }) }
	case sshconn.KindRDP:
		rc, err := rdpconn.Dial(ctx, tailnet.DialContext, h.HostPort(), rdpconn.Options{User: h.User, Password: password, Width: 1280, Height: 800, Name: c.deviceName})
		if err != nil {
			switch {
			case errors.Is(err, rdpconn.ErrNeedPassword):
				return res(result{Code: "need-password", Message: "输入 " + h.Target() + " 的密码"})
			case errors.Is(err, rdpconn.ErrAuth):
				return res(result{Code: "auth", Message: "用户名或密码不对"})
			case errors.Is(err, rdpconn.ErrOldSecurity):
				return res(result{Code: "error", Message: h.Label() + " 只支持旧的 RDP 加密：在 Windows 的远程桌面设置里打开「要求使用网络级别身份验证」"})
			}
			return res(result{Code: "error", Message: "连不上 " + h.Target() + "：" + err.Error()})
		}
		s = &rdpDesktop{c: rc}
		run = func(onUpdate func()) error { return rc.Run(func(image.Rectangle) { onUpdate() }) }
	default:
		return res(result{Code: "error", Message: h.Label() + " 是 SSH 服务器"})
	}
	if remember && password != "" {
		_ = st.SetPassword(h.ID, password)
	}
	c.deskMu.Lock()
	if c.deskGen != gen {
		c.deskMu.Unlock()
		_ = s.Close()
		return res(result{Code: "error", Message: "已取消"})
	}
	c.desk = s
	c.deskMu.Unlock()

	p := &deskPump{s: s, sink: sink, kick: make(chan struct{}, 1), done: make(chan struct{})}
	go p.loop()
	go func() {
		err := run(p.changed)
		close(p.done)
		c.deskMu.Lock()
		mine := c.desk == s
		if mine {
			c.desk = nil
		}
		c.deskMu.Unlock()
		if sink != nil {
			msg := ""
			if mine && err != nil {
				msg = "连接断了：" + err.Error()
			}
			sink.OnDesktopClosed(msg)
		}
	}()
	w, hh := s.Size()
	return res(result{OK: true, Width: w, Height: hh})
}

// DesktopInput sends a click, drag, scroll, key or text to the open remote desktop: a
// protocol.InputEvent as JSON, coordinates relative to the screen (0–1). Scroll deltas are in
// wheel notches, positive down.
func (c *Core) DesktopInput(eventJSON string) {
	c.deskMu.Lock()
	s := c.desk
	c.deskMu.Unlock()
	var ev protocol.InputEvent
	if s != nil && json.Unmarshal([]byte(eventJSON), &ev) == nil {
		s.Input(ev)
	}
}

// CloseDesktop closes the open remote desktop, if any.
func (c *Core) CloseDesktop() {
	c.deskMu.Lock()
	s := c.desk
	c.desk = nil
	c.deskGen++
	c.deskMu.Unlock()
	if s != nil {
		_ = s.Close()
	}
}

// deskPump turns screen changes into JPEG pictures, at most every deskInterval.
type deskPump struct {
	s    desktopSession
	sink DesktopSink
	kick chan struct{}
	done chan struct{}
	seq  int64
}

func (p *deskPump) changed() {
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

func (p *deskPump) loop() {
	for {
		select {
		case <-p.done:
			return
		case <-p.kick:
		}
		if b, w, h := deskJPEG(p.s); b != nil && p.sink != nil {
			p.seq++
			p.sink.OnDesktopFrame(w, h, p.seq, b)
		}
		select {
		case <-p.done:
			return
		case <-time.After(deskInterval):
		}
	}
}

// deskJPEG encodes the screen, scaled to deskMaxWidth at most.
func deskJPEG(s desktopSession) ([]byte, int, int) {
	var img image.Image
	s.Snapshot(func(fb *image.RGBA) {
		w, h := fb.Rect.Dx(), fb.Rect.Dy()
		if w == 0 || h == 0 {
			return
		}
		if w > deskMaxWidth {
			dst := image.NewRGBA(image.Rect(0, 0, deskMaxWidth, h*deskMaxWidth/w))
			draw.ApproxBiLinear.Scale(dst, dst.Rect, fb, fb.Rect, draw.Src, nil)
			img = dst
		} else {
			cp := image.NewRGBA(fb.Rect)
			copy(cp.Pix, fb.Pix)
			img = cp
		}
	})
	if img == nil {
		return nil, 0, 0
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75}) != nil {
		return nil, 0, 0
	}
	return buf.Bytes(), img.Bounds().Dx(), img.Bounds().Dy()
}

// vncDesktop is a VNC server's screen with the phone's input turned into pointer and key events.
type vncDesktop struct {
	v       *vncconn.Conn
	mu      sync.Mutex
	x, y    int
	buttons uint8
}

func (d *vncDesktop) Size() (int, int)             { return d.v.Size() }
func (d *vncDesktop) Snapshot(f func(*image.RGBA)) { d.v.Snapshot(f) }
func (d *vncDesktop) Close() error                 { return d.v.Close() }

// vncButton is a protocol button's bit: 0 left, 1 right, 2 middle.
func vncButton(b int) uint8 {
	switch b {
	case 1:
		return 4
	case 2:
		return 2
	}
	return 1
}

func (d *vncDesktop) Input(ev protocol.InputEvent) {
	d.mu.Lock()
	defer d.mu.Unlock()
	w, h := d.v.Size()
	// No position (rx and ry both 0) means where the pointer already is.
	at := func() {
		if ev.RX != 0 || ev.RY != 0 {
			d.x, d.y = int(ev.RX*float64(w)), int(ev.RY*float64(h))
		}
	}
	switch ev.Kind {
	case protocol.InputMouseMove, protocol.InputMouseDrag:
		at()
		_ = d.v.Pointer(d.x, d.y, d.buttons)
	case protocol.InputMouseDown:
		at()
		d.buttons |= vncButton(ev.Button)
		_ = d.v.Pointer(d.x, d.y, d.buttons)
	case protocol.InputMouseUp:
		at()
		d.buttons &^= vncButton(ev.Button)
		_ = d.v.Pointer(d.x, d.y, d.buttons)
	case protocol.InputMouseScroll:
		at()
		for _, wheel := range []struct {
			delta    float64
			neg, pos uint8
		}{{ev.DeltaY, 8, 16}, {ev.DeltaX, 32, 64}} {
			bit := wheel.pos
			if wheel.delta < 0 {
				bit = wheel.neg
			}
			n := min(int(math.Round(math.Abs(wheel.delta))), 20)
			if wheel.delta != 0 && n == 0 {
				n = 1
			}
			for i := 0; i < n; i++ {
				_ = d.v.Pointer(d.x, d.y, d.buttons|bit)
				_ = d.v.Pointer(d.x, d.y, d.buttons)
			}
		}
	case protocol.InputKeyDown, protocol.InputKeyShortcut:
		sym := keysym(ev.Key)
		if sym == 0 {
			return
		}
		var mods []uint32
		for _, m := range ev.Modifiers {
			if s := modKeysym(m); s != 0 {
				mods = append(mods, s)
			}
		}
		for _, m := range mods {
			_ = d.v.Key(m, true)
		}
		_ = d.v.Key(sym, true)
		_ = d.v.Key(sym, false)
		for i := len(mods) - 1; i >= 0; i-- {
			_ = d.v.Key(mods[i], false)
		}
	case protocol.InputIMEText:
		for _, r := range ev.Text {
			sym := runeKeysym(r)
			_ = d.v.Key(sym, true)
			_ = d.v.Key(sym, false)
		}
		switch ev.Submit {
		case protocol.SubmitEnter:
			_ = d.v.Key(0xff0d, true)
			_ = d.v.Key(0xff0d, false)
		}
	}
}

// rdpDesktop is a Windows desktop over RDP with the phone's input turned into fast-path events.
type rdpDesktop struct {
	c    *rdpconn.Conn
	mu   sync.Mutex
	x, y int
}

func (d *rdpDesktop) Size() (int, int)             { return d.c.Size() }
func (d *rdpDesktop) Snapshot(f func(*image.RGBA)) { d.c.Snapshot(f) }
func (d *rdpDesktop) Close() error                 { return d.c.Close() }

func (d *rdpDesktop) Input(ev protocol.InputEvent) {
	d.mu.Lock()
	defer d.mu.Unlock()
	w, h := d.c.Size()
	if ev.RX != 0 || ev.RY != 0 {
		d.x, d.y = min(int(ev.RX*float64(w)), w-1), min(int(ev.RY*float64(h)), h-1)
	}
	switch ev.Kind {
	case protocol.InputMouseMove, protocol.InputMouseDrag:
		_ = d.c.Mouse(d.x, d.y)
	case protocol.InputMouseDown, protocol.InputMouseUp:
		_ = d.c.Button(ev.Button, ev.Kind == protocol.InputMouseDown, d.x, d.y)
	case protocol.InputMouseScroll:
		for _, wheel := range []struct {
			delta    float64
			sideways bool
		}{{ev.DeltaY, false}, {ev.DeltaX, true}} {
			n := min(int(math.Round(math.Abs(wheel.delta))), 20)
			if wheel.delta != 0 && n == 0 {
				n = 1
			}
			if wheel.delta < 0 {
				n = -n
			}
			if n != 0 {
				_ = d.c.Wheel(n, wheel.sideways, d.x, d.y)
			}
		}
	case protocol.InputKeyDown, protocol.InputKeyShortcut:
		_, _ = d.c.Key(ev.Key, ev.Modifiers)
	case protocol.InputIMEText:
		_ = d.c.Text(ev.Text)
		if ev.Submit == protocol.SubmitEnter {
			_, _ = d.c.Key("enter", nil)
		}
	}
}

// X keysyms of the protocol's key names.
var keysyms = map[string]uint32{
	"enter": 0xff0d, "return": 0xff0d, "escape": 0xff1b, "esc": 0xff1b, "tab": 0xff09,
	"backspace": 0xff08, "delete": 0xffff, "forward_delete": 0xffff, "space": 0x20,
	"up": 0xff52, "down": 0xff54, "left": 0xff51, "right": 0xff53,
	"home": 0xff50, "end": 0xff57, "pageup": 0xff55, "page_up": 0xff55, "pagedown": 0xff56, "page_down": 0xff56,
	"insert": 0xff63,
}

func keysym(name string) uint32 {
	n := strings.ToLower(name)
	if s, ok := keysyms[n]; ok {
		return s
	}
	if len(n) >= 2 && n[0] == 'f' {
		var f int
		for _, ch := range n[1:] {
			if ch < '0' || ch > '9' {
				f = 0
				break
			}
			f = f*10 + int(ch-'0')
		}
		if f >= 1 && f <= 24 {
			return 0xffbe + uint32(f-1)
		}
	}
	if r, size := utf8.DecodeRuneInString(name); size == len(name) && r != utf8.RuneError {
		return runeKeysym(r)
	}
	return 0
}

func modKeysym(m string) uint32 {
	switch strings.ToLower(m) {
	case "shift":
		return 0xffe1
	case "ctrl", "control":
		return 0xffe3
	case "alt", "option":
		return 0xffe9
	case "cmd", "meta", "win", "super":
		return 0xffeb // Super_L: Command on a Mac, the Windows key elsewhere
	}
	return 0
}

// runeKeysym is a character's keysym: Latin-1 as itself, the rest as Unicode keysyms.
func runeKeysym(r rune) uint32 {
	switch r {
	case '\n', '\r':
		return 0xff0d
	case '\t':
		return 0xff09
	case '\b':
		return 0xff08
	}
	if r < 0x100 {
		return uint32(r)
	}
	return 0x01000000 | uint32(r)
}
