//go:build linux && !android

package platform

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"

	"anyremote/internal/protocol"
)

// InjectInput plays the clients' mouse and keys through XTEST. Coordinates are as on the Mac: RX, RY
// (0–1) of the window's inside, or of the whole screen for a display ID.
func (p *linuxProvider) InjectInput(ev protocol.InputEvent) error {
	if p.wl != nil {
		p.inputMu.Lock()
		defer p.inputMu.Unlock()
		return p.wl.injectInput(ev)
	}
	x, err := p.session()
	if err != nil {
		return err
	}
	if !x.hasXTest {
		return errors.New("X 服务器没有 XTEST 扩展，不能模拟鼠标键盘")
	}
	p.inputMu.Lock()
	defer p.inputMu.Unlock()

	wx, wy, ww, wh, err := x.targetRect(ev.WindowID)
	if err != nil {
		return err
	}
	rx, ry := math.Min(1, math.Max(0, ev.RX)), math.Min(1, math.Max(0, ev.RY))
	px := wx + min(ww-1, int(rx*float64(ww)))
	py := wy + min(wh-1, int(ry*float64(wh)))
	isWindow := ev.WindowID != 0 && !protocol.IsDisplayStream(ev.WindowID)
	focus := func() {
		if isWindow {
			_ = x.focus(xproto.Window(ev.WindowID))
		}
	}
	mods := x11ModifierKeysyms(ev.Modifiers)

	switch ev.Kind {
	case protocol.InputMouseMove, protocol.InputMouseDrag:
		x.motion(px, py)
	case protocol.InputMouseDown:
		focus()
		x.motion(px, py)
		x.withKeys(mods, func() { x.fake(xproto.ButtonPress, x11Button(ev.Button)) })
	case protocol.InputMouseUp:
		x.motion(px, py)
		x.withKeys(mods, func() { x.fake(xproto.ButtonRelease, x11Button(ev.Button)) })
	case protocol.InputMouseScroll:
		x.motion(px, py)
		var ny, nx int
		ny, p.scrollCarryY = x11WheelClicks(ev.DeltaY, p.scrollCarryY)
		nx, p.scrollCarryX = x11WheelClicks(ev.DeltaX, p.scrollCarryX)
		x.withKeys(mods, func() {
			x.wheel(ny, 4, 5) // positive: up
			x.wheel(nx, 6, 7) // positive: left
		})
	case protocol.InputKeyDown, protocol.InputKeyUp, protocol.InputKeyShortcut:
		focus()
		name := ev.Key
		if name == "" {
			n, ok := macKeyNames[ev.KeyCode]
			if !ok {
				return fmt.Errorf("不认识的按键代码 %d", ev.KeyCode)
			}
			name = n
		}
		ks, ok := x11KeysymForName(name)
		if !ok {
			return fmt.Errorf("不认识的按键 %q", name)
		}
		return x.key(ks, mods, ev.Kind)
	case protocol.InputIMEText:
		focus()
		var err error
		if ev.Text != "" {
			err = x.typeText(ev.Text)
		}
		switch ev.Submit {
		case protocol.SubmitEnter:
			time.Sleep(15 * time.Millisecond)
			_ = x.key(xkReturn, nil, protocol.InputKeyShortcut)
		case protocol.SubmitCmdEnter:
			time.Sleep(15 * time.Millisecond)
			_ = x.key(xkReturn, []uint32{xkControlL}, protocol.InputKeyShortcut)
		}
		return err
	default:
		return fmt.Errorf("不支持的输入类型 %q", ev.Kind)
	}
	x.sync()
	return nil
}

// x11Button is the X button for the clients' 0 left, 1 right, 2 middle.
func x11Button(b int) byte {
	switch b {
	case 1:
		return 3
	case 2:
		return 2
	}
	return 1
}

func (s *x11Session) fake(typ, detail byte) {
	xtest.FakeInput(s.c, typ, detail, 0, s.root, 0, 0, 0)
}

func (s *x11Session) motion(x, y int) {
	xtest.FakeInput(s.c, xproto.MotionNotify, 0, 0, s.root, int16(x), int16(y), 0)
}

func (s *x11Session) wheel(n int, pos, neg byte) {
	b := pos
	if n < 0 {
		b, n = neg, -n
	}
	for i := 0; i < min(n, 50); i++ {
		s.fake(xproto.ButtonPress, b)
		s.fake(xproto.ButtonRelease, b)
	}
}

// withKeys holds modifier keys down while f runs.
func (s *x11Session) withKeys(mods []uint32, f func()) {
	s.keyMu.Lock()
	s.loadKeymap()
	var held []xproto.Keycode
	for _, m := range mods {
		if kc, _, ok := s.lookup(m); ok {
			s.fake(xproto.KeyPress, byte(kc))
			held = append(held, kc)
		}
	}
	s.keyMu.Unlock()
	f()
	for i := len(held) - 1; i >= 0; i-- {
		s.fake(xproto.KeyRelease, byte(held[i]))
	}
}

// key presses, releases or taps (a shortcut) the key of keysym ks with modifiers.
func (s *x11Session) key(ks uint32, mods []uint32, kind protocol.InputEventKind) error {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	s.loadKeymap()
	kc, shift, ok := s.lookup(ks)
	var restore []xproto.Keycode
	if !ok {
		spares := s.spareKeycodes()
		if len(spares) == 0 {
			return fmt.Errorf("键盘映射里没有按键 0x%x，也没有空位可借", ks)
		}
		kc = spares[0]
		s.setKeycodes(map[uint32]xproto.Keycode{ks: kc})
		restore = []xproto.Keycode{kc}
	}
	if shift && !containsKeysym(mods, xkShiftL) && kind != protocol.InputKeyUp {
		mods = append(append([]uint32(nil), mods...), xkShiftL)
	}
	var modKCs []xproto.Keycode
	for _, m := range mods {
		if mk, _, ok := s.lookup(m); ok {
			modKCs = append(modKCs, mk)
		}
	}
	press := func() {
		for _, mk := range modKCs {
			s.fake(xproto.KeyPress, byte(mk))
		}
		s.fake(xproto.KeyPress, byte(kc))
	}
	release := func() {
		s.fake(xproto.KeyRelease, byte(kc))
		for i := len(modKCs) - 1; i >= 0; i-- {
			s.fake(xproto.KeyRelease, byte(modKCs[i]))
		}
	}
	switch kind {
	case protocol.InputKeyDown:
		press()
	case protocol.InputKeyUp:
		release()
	default:
		press()
		release()
	}
	s.sync()
	if restore != nil {
		time.Sleep(40 * time.Millisecond)
		s.clearKeycodes(restore)
	}
	return nil
}

func containsKeysym(l []uint32, k uint32) bool {
	for _, v := range l {
		if v == k {
			return true
		}
	}
	return false
}

// typeText types text, any characters: those the keyboard map lacks (Chinese, emoji) are put on
// unused keycodes for the moment they are typed, as xdotool does.
func (s *x11Session) typeText(text string) error {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	s.loadKeymap()
	runes := []rune(text)
	spares := s.spareKeycodes()
	skipped := 0
	for i := 0; i < len(runes); {
		// A run of text whose missing characters fit on the spare keycodes.
		remap := map[uint32]xproto.Keycode{}
		j := i
		for ; j < len(runes); j++ {
			ks := x11KeysymForRune(runes[j])
			if ks == 0 {
				continue
			}
			if _, _, ok := s.lookup(ks); ok {
				continue
			}
			if _, ok := remap[ks]; ok {
				continue
			}
			if len(remap) == len(spares) {
				break
			}
			remap[ks] = spares[len(remap)]
		}
		if j == i { // no spare keycodes at all: this character can't be typed
			skipped++
			i++
			continue
		}
		if len(remap) > 0 {
			s.setKeycodes(remap)
			s.sync()
			time.Sleep(30 * time.Millisecond) // let the apps load the new map before the keys come
		}
		for k := i; k < j; k++ {
			ks := x11KeysymForRune(runes[k])
			if ks == 0 {
				continue
			}
			kc, shift, ok := s.lookup(ks)
			if !ok {
				if kc, ok = remap[ks]; !ok {
					skipped++
					continue
				}
				shift = false
			}
			var shiftKC xproto.Keycode
			if shift {
				shiftKC, _, _ = s.lookup(xkShiftL)
				s.fake(xproto.KeyPress, byte(shiftKC))
			}
			s.fake(xproto.KeyPress, byte(kc))
			s.fake(xproto.KeyRelease, byte(kc))
			if shift {
				s.fake(xproto.KeyRelease, byte(shiftKC))
			}
		}
		s.sync()
		if len(remap) > 0 {
			time.Sleep(40 * time.Millisecond)
			kcs := make([]xproto.Keycode, 0, len(remap))
			for _, kc := range remap {
				kcs = append(kcs, kc)
			}
			s.clearKeycodes(kcs)
		}
		i = j
	}
	if skipped > 0 {
		return fmt.Errorf("有 %d 个字符没法输入（键盘映射没有空位）", skipped)
	}
	return nil
}

// loadKeymap reads the keyboard map again when it changed. keyMu held.
func (s *x11Session) loadKeymap() {
	if !s.keymapDirty.Swap(false) && s.keysyms != nil {
		return
	}
	n := int(s.maxKC) - int(s.minKC) + 1
	r, err := xproto.GetKeyboardMapping(s.c, s.minKC, byte(n)).Reply()
	if err != nil {
		s.keymapDirty.Store(true)
		return
	}
	s.perKC = int(r.KeysymsPerKeycode)
	s.keysyms = make([]uint32, len(r.Keysyms))
	for i, k := range r.Keysyms {
		s.keysyms[i] = uint32(k)
	}
}

// lookup finds the keycode that types ks, and whether shift must be held for it. keyMu held.
func (s *x11Session) lookup(ks uint32) (xproto.Keycode, bool, bool) {
	kc, shift, ok := x11Lookup(s.keysyms, s.perKC, byte(s.minKC), ks)
	return xproto.Keycode(kc), shift, ok
}

// spareKeycodes are keycodes with nothing on them, to lend to characters the map lacks. keyMu held.
func (s *x11Session) spareKeycodes() []xproto.Keycode {
	var out []xproto.Keycode
	for _, kc := range x11SpareKeycodes(s.keysyms, s.perKC, byte(s.minKC), 8) {
		out = append(out, xproto.Keycode(kc))
	}
	return out
}

// setKeycodes puts keysyms on keycodes (on both shift levels). keyMu held.
func (s *x11Session) setKeycodes(m map[uint32]xproto.Keycode) {
	for ks, kc := range m {
		syms := make([]xproto.Keysym, s.perKC)
		for i := 0; i < min(2, s.perKC); i++ {
			syms[i] = xproto.Keysym(ks)
		}
		xproto.ChangeKeyboardMapping(s.c, 1, kc, byte(s.perKC), syms)
		s.setLocal(kc, syms)
	}
}

// clearKeycodes empties lent keycodes again. keyMu held.
func (s *x11Session) clearKeycodes(kcs []xproto.Keycode) {
	for _, kc := range kcs {
		syms := make([]xproto.Keysym, s.perKC)
		xproto.ChangeKeyboardMapping(s.c, 1, kc, byte(s.perKC), syms)
		s.setLocal(kc, syms)
	}
	s.sync()
}

func (s *x11Session) setLocal(kc xproto.Keycode, syms []xproto.Keysym) {
	i := int(kc-s.minKC) * s.perKC
	if i >= 0 && i+s.perKC <= len(s.keysyms) {
		for j, k := range syms {
			s.keysyms[i+j] = uint32(k)
		}
	}
}
