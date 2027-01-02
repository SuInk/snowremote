// Package remotedesk opens the whole screen of a computer that doesn't run SnowRemote, over VNC (macOS
// Screen Sharing, x11vnc, TigerVNC, a Raspberry Pi) or RDP (Windows), and turns SnowRemote's input
// events into theirs. The phones (mobilecore) and the desktop app (uiapp) both show it.
package remotedesk

import (
	"context"
	"errors"
	"image"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"anyremote/internal/protocol"
	"anyremote/internal/rdpconn"
	"anyremote/internal/sshconn"
	"anyremote/internal/tailnet"
	"anyremote/internal/vncconn"
)

// Session is one open remote desktop.
type Session interface {
	CanResize() bool
	Resize(w, h int) error
	ResizeDenied() bool
	Size() (w, h int)
	// Snapshot shows f the screen as it is, held still while f runs.
	Snapshot(f func(*image.RGBA))
	// Input takes a protocol event, positions relative to the screen (0–1, both 0 for where the
	// pointer is) and scroll deltas in wheel notches, positive down.
	Input(ev protocol.InputEvent)
	// Run reads the screen until the desktop closes, calling onUpdate at each change.
	Run(onUpdate func()) error
	Close() error
}

// Errors of Dial for the user to act on; anything else is the network's.
var (
	ErrNeedPassword = errors.New("remotedesk: a password is needed")
	ErrAuth         = errors.New("remotedesk: the server refused the sign-in")
	ErrNoSecurity   = errors.New("remotedesk: no way to sign in that both know")
	ErrOldSecurity  = errors.New("remotedesk: the server has no network level authentication")
	ErrNotDesktop   = errors.New("remotedesk: an SSH server")
)

// Options are what an RDP server is asked for: the screen's size, and this device's name.
type Options struct {
	Width, Height int
	Name          string
}

// Dial signs in to the VNC or RDP server h.
func Dial(ctx context.Context, h sshconn.Host, password string, o Options) (Session, error) {
	switch h.Proto() {
	case sshconn.KindVNC:
		v, err := vncconn.Dial(ctx, tailnet.DialContext, h.HostPort(), vncconn.Options{User: h.User, Password: password})
		switch {
		case err == nil:
			return &vncDesktop{v: v}, nil
		case errors.Is(err, vncconn.ErrNeedPassword):
			return nil, ErrNeedPassword
		case errors.Is(err, vncconn.ErrAuth):
			return nil, ErrAuth
		case errors.Is(err, vncconn.ErrNoSecurity):
			return nil, ErrNoSecurity
		}
		return nil, err
	case sshconn.KindRDP:
		c, err := rdpconn.Dial(ctx, tailnet.DialContext, h.HostPort(), rdpconn.Options{User: h.User, Password: password, Width: o.Width, Height: o.Height, Name: o.Name})
		switch {
		case err == nil:
			return &rdpDesktop{c: c}, nil
		case errors.Is(err, rdpconn.ErrNeedPassword):
			return nil, ErrNeedPassword
		case errors.Is(err, rdpconn.ErrAuth):
			return nil, ErrAuth
		case errors.Is(err, rdpconn.ErrOldSecurity):
			return nil, ErrOldSecurity
		}
		return nil, err
	}
	return nil, ErrNotDesktop
}

// vncDesktop is a VNC server's screen with this device's input turned into pointer and key events.
type vncDesktop struct {
	v       *vncconn.Conn
	mu      sync.Mutex
	x, y    int
	buttons uint8
	held    []uint32        // modifiers down for a click (⇧-click), until its button is up
	down    map[uint32]bool // keys held via InputKeyDown until InputKeyUp or Close
}

// hold keeps exactly these modifiers down.
func (d *vncDesktop) hold(mods []string) {
	for _, s := range d.held {
		_ = d.v.Key(s, false)
	}
	d.held = nil
	for _, m := range mods {
		if s := modKeysym(m); s != 0 {
			_ = d.v.Key(s, true)
			d.held = append(d.held, s)
		}
	}
}

func (d *vncDesktop) Size() (int, int)             { return d.v.Size() }
func (d *vncDesktop) Snapshot(f func(*image.RGBA)) { d.v.Snapshot(f) }
func (d *vncDesktop) Close() error {
	d.mu.Lock()
	for sym := range d.down {
		_ = d.v.Key(sym, false)
	}
	d.down = nil
	d.hold(nil)
	d.mu.Unlock()
	return d.v.Close()
}
func (d *vncDesktop) Run(onUpdate func()) error {
	return d.v.Run(func(image.Rectangle) { onUpdate() })
}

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
	ev.Key = keyChar(ev.Key)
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
		d.hold(ev.Modifiers)
		d.buttons |= vncButton(ev.Button)
		_ = d.v.Pointer(d.x, d.y, d.buttons)
	case protocol.InputMouseUp:
		at()
		d.buttons &^= vncButton(ev.Button)
		_ = d.v.Pointer(d.x, d.y, d.buttons)
		if d.buttons == 0 {
			d.hold(nil)
		}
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
	case protocol.InputKeyDown:
		sym := keysym(ev.Key)
		if sym == 0 {
			return
		}
		for _, m := range ev.Modifiers {
			if s := modKeysym(m); s != 0 {
				_ = d.v.Key(s, true)
			}
		}
		if d.down == nil {
			d.down = map[uint32]bool{}
		}
		d.down[sym] = true
		_ = d.v.Key(sym, true)
	case protocol.InputKeyUp:
		sym := keysym(ev.Key)
		if sym == 0 {
			return
		}
		delete(d.down, sym)
		_ = d.v.Key(sym, false)
		for i := len(ev.Modifiers) - 1; i >= 0; i-- {
			if s := modKeysym(ev.Modifiers[i]); s != 0 {
				_ = d.v.Key(s, false)
			}
		}
	case protocol.InputKeyShortcut:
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

// TypePassword spaces out VNC key transitions for lock screens that drop
// back-to-back events. Keep normal typing and RDP's Unicode input unchanged.
func TypePassword(s Session, password string, submit bool) bool {
	// Tabs or line breaks can switch fields or submit a partial password.
	if password == "" || strings.ContainsAny(password, "\r\n\t") {
		return false
	}
	d, ok := s.(*vncDesktop)
	if !ok {
		ev := protocol.InputEvent{Kind: protocol.InputIMEText, Text: password}
		if submit {
			ev.Submit = protocol.SubmitEnter
		}
		s.Input(ev)
		return true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	press := func(sym uint32) bool {
		if d.v.Key(sym, true) != nil {
			return false
		}
		time.Sleep(20 * time.Millisecond)
		return d.v.Key(sym, false) == nil
	}
	for _, r := range password {
		if !press(runeKeysym(r)) {
			return false
		}
		time.Sleep(40 * time.Millisecond)
	}
	if submit {
		time.Sleep(100 * time.Millisecond)
		return press(0xff0d)
	}
	return true
}

// rdpDesktop is a Windows desktop over RDP with this device's input turned into fast-path events.
type rdpDesktop struct {
	c    *rdpconn.Conn
	mu   sync.Mutex
	x, y int
	held []string        // modifiers down for a click, until its button is up
	down map[string]bool // keys held via InputKeyDown until InputKeyUp or Close
}

func (d *rdpDesktop) Size() (int, int)             { return d.c.Size() }
func (d *rdpDesktop) Snapshot(f func(*image.RGBA)) { d.c.Snapshot(f) }
func (d *rdpDesktop) Close() error {
	d.mu.Lock()
	for k := range d.down {
		_, _ = d.c.KeyHold(k, false)
	}
	d.down = nil
	if len(d.held) > 0 {
		_ = d.c.Modifiers(d.held, false)
		d.held = nil
	}
	d.mu.Unlock()
	return d.c.Close()
}
func (d *rdpDesktop) Run(onUpdate func()) error {
	return d.c.Run(func(image.Rectangle) { onUpdate() })
}

func (d *rdpDesktop) Input(ev protocol.InputEvent) {
	ev.Key = keyChar(ev.Key)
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
		down := ev.Kind == protocol.InputMouseDown
		if down && len(ev.Modifiers) > 0 {
			d.held = ev.Modifiers
			_ = d.c.Modifiers(d.held, true)
		}
		_ = d.c.Button(ev.Button, down, d.x, d.y)
		if !down && len(d.held) > 0 {
			_ = d.c.Modifiers(d.held, false)
			d.held = nil
		}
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
	case protocol.InputKeyDown:
		if len(ev.Modifiers) > 0 {
			_ = d.c.Modifiers(ev.Modifiers, true)
		}
		if ok, _ := d.c.KeyHold(ev.Key, true); ok {
			if d.down == nil {
				d.down = map[string]bool{}
			}
			d.down[strings.ToLower(ev.Key)] = true
		} else {
			_, _ = d.c.Key(ev.Key, ev.Modifiers)
			if len(ev.Modifiers) > 0 {
				_ = d.c.Modifiers(ev.Modifiers, false)
			}
		}
	case protocol.InputKeyUp:
		delete(d.down, strings.ToLower(ev.Key))
		_, _ = d.c.KeyHold(ev.Key, false)
		if len(ev.Modifiers) > 0 {
			_ = d.c.Modifiers(ev.Modifiers, false)
		}
	case protocol.InputKeyShortcut:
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
	"insert": 0xff63, "win": 0xffeb,
}

// punctuation is the protocol's names of the keys that type punctuation.
var punctuation = map[string]string{
	"minus": "-", "equal": "=", "comma": ",", "period": ".", "slash": "/", "semicolon": ";", "quote": "'",
	"bracketleft": "[", "bracketright": "]", "backslash": "\\", "backquote": "`",
}

// keyChar is name, or the character it types when it is a punctuation key's.
func keyChar(name string) string {
	if ch, ok := punctuation[strings.ToLower(name)]; ok {
		return ch
	}
	return name
}

func keysym(name string) uint32 {
	n := strings.ToLower(name)
	if s, ok := keysyms[n]; ok {
		return s
	}
	if s := modKeysym(n); s != 0 {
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

// Resize changes the remote framebuffer, independently of local magnification.
func (d *vncDesktop) CanResize() bool       { return d.v.CanResize() }
func (d *vncDesktop) Resize(w, h int) error { return d.v.Resize(w, h) }
func (d *vncDesktop) ResizeDenied() bool    { return d.v.ResizeDenied() }
func (d *rdpDesktop) CanResize() bool       { return d.c.CanResize() }
func (d *rdpDesktop) Resize(w, h int) error { return d.c.Resize(w, h) }
func (d *rdpDesktop) ResizeDenied() bool    { return false }
