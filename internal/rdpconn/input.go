package rdpconn

// Fast-path input ([MS-RDPBCGR] 2.2.8.1.2): keyboard scan codes, Unicode characters and the mouse.

import (
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

const (
	evScancode = 0
	evMouse    = 1
	evUnicode  = 4

	kbdRelease  = 0x01
	kbdExtended = 0x02

	ptrMove     = 0x0800
	ptrDown     = 0x8000
	ptrButton1  = 0x1000 // left
	ptrButton2  = 0x2000 // right
	ptrButton3  = 0x4000 // middle
	ptrWheel    = 0x0200
	ptrWheelNeg = 0x0100
	ptrHWheel   = 0x0400
)

// event is one fast-path input event, its header byte first.
type event []byte

func (c *Conn) sendEvents(evs ...event) error {
	for len(evs) > 0 {
		n := min(len(evs), 15)
		var body []byte
		for _, e := range evs[:n] {
			body = append(body, e...)
		}
		evs = evs[n:]
		total := 1 + 1 + len(body)
		if total >= 0x80 {
			total++
		}
		b := []byte{byte(n << 2)}
		if total >= 0x80 {
			b = append(b, 0x80|byte(total>>8), byte(total))
		} else {
			b = append(b, byte(total))
		}
		if err := c.write(append(b, body...)); err != nil {
			return err
		}
	}
	return nil
}

func scanEvent(code byte, extended, release bool) event {
	var f byte
	if release {
		f |= kbdRelease
	}
	if extended {
		f |= kbdExtended
	}
	return event{evScancode<<5 | f, code}
}

func mouseEvent(flags uint16, x, y int) event {
	e := event{evMouse << 5}
	e = binary.LittleEndian.AppendUint16(e, flags)
	e = binary.LittleEndian.AppendUint16(e, uint16(max(x, 0)))
	return binary.LittleEndian.AppendUint16(e, uint16(max(y, 0)))
}

// Mouse moves the pointer to (x, y).
func (c *Conn) Mouse(x, y int) error { return c.sendEvents(mouseEvent(ptrMove, x, y)) }

// Button presses or releases button 0 (left), 1 (right) or 2 (middle) at (x, y).
func (c *Conn) Button(button int, down bool, x, y int) error {
	f := uint16(ptrButton1)
	switch button {
	case 1:
		f = ptrButton2
	case 2:
		f = ptrButton3
	}
	if down {
		f |= ptrDown
	}
	return c.sendEvents(mouseEvent(f, x, y))
}

// Wheel turns the wheel by notches at (x, y): positive is down (towards the user), and horizontal
// when sideways.
func (c *Conn) Wheel(notches int, sideways bool, x, y int) error {
	var evs []event
	for notches != 0 {
		step := max(min(notches, 1), -1)
		notches -= step
		f := uint16(ptrWheel)
		if sideways {
			f = ptrHWheel
		}
		if step > 0 != sideways { // down, or left
			f |= ptrWheelNeg | (0x200 - 120)
		} else {
			f |= 120
		}
		evs = append(evs, mouseEvent(f, x, y))
	}
	return c.sendEvents(evs...)
}

// Text types s as Unicode characters.
func (c *Conn) Text(s string) error {
	var evs []event
	for _, u := range utf16.Encode([]rune(s)) {
		if u == '\n' || u == '\r' {
			evs = append(evs, scanEvent(0x1c, false, false), scanEvent(0x1c, false, true))
			continue
		}
		down := binary.LittleEndian.AppendUint16(event{evUnicode << 5}, u)
		up := binary.LittleEndian.AppendUint16(event{evUnicode<<5 | kbdRelease}, u)
		evs = append(evs, down, up)
	}
	return c.sendEvents(evs...)
}

type scan struct {
	code     byte
	extended bool
}

var namedScans = map[string]scan{
	"escape": {0x01, false}, "esc": {0x01, false}, "backspace": {0x0e, false}, "tab": {0x0f, false},
	"win": {0x5b, true}, "enter": {0x1c, false}, "return": {0x1c, false}, "space": {0x39, false},
	"home": {0x47, true}, "up": {0x48, true}, "pageup": {0x49, true}, "page_up": {0x49, true},
	"left": {0x4b, true}, "right": {0x4d, true}, "end": {0x4f, true}, "down": {0x50, true},
	"pagedown": {0x51, true}, "page_down": {0x51, true}, "insert": {0x52, true},
	"delete": {0x53, true}, "forward_delete": {0x53, true},
	"f1": {0x3b, false}, "f2": {0x3c, false}, "f3": {0x3d, false}, "f4": {0x3e, false},
	"f5": {0x3f, false}, "f6": {0x40, false}, "f7": {0x41, false}, "f8": {0x42, false},
	"f9": {0x43, false}, "f10": {0x44, false}, "f11": {0x57, false}, "f12": {0x58, false},
}

// Scan codes of the US layout's letters and digits, for shortcuts such as Ctrl+C.
const letterRows = "qwertyuiop" + "asdfghjkl" + "zxcvbnm"

// The US layout's other keys, by the character they type without Shift.
var punctScans = map[byte]byte{
	'-': 0x0c, '=': 0x0d, '[': 0x1a, ']': 0x1b, ';': 0x27, '\'': 0x28, '`': 0x29, '\\': 0x2b,
	',': 0x33, '.': 0x34, '/': 0x35,
}

func charScan(r byte) (scan, bool) {
	if code, ok := punctScans[r]; ok {
		return scan{code, false}, true
	}
	switch {
	case r >= '1' && r <= '9':
		return scan{0x02 + r - '1', false}, true
	case r == '0':
		return scan{0x0b, false}, true
	}
	i := strings.IndexByte(letterRows, r)
	switch {
	case i < 0:
		return scan{}, false
	case i < 10:
		return scan{0x10 + byte(i), false}, true
	case i < 19:
		return scan{0x1e + byte(i-10), false}, true
	}
	return scan{0x2c + byte(i-19), false}, true
}

func modScan(m string) (scan, bool) {
	switch strings.ToLower(m) {
	case "shift":
		return scan{0x2a, false}, true
	case "ctrl", "control", "cmd": // Command's shortcuts are Ctrl's on Windows
		return scan{0x1d, false}, true
	case "alt", "option":
		return scan{0x38, false}, true
	case "win", "super", "meta":
		return scan{0x5b, true}, true
	}
	return scan{}, false
}

// Modifiers presses or releases modifier keys, as for a click with ⇧ held.
func (c *Conn) Modifiers(names []string, down bool) error {
	var evs []event
	for _, m := range names {
		if s, ok := modScan(m); ok {
			evs = append(evs, scanEvent(s.code, s.extended, !down))
		}
	}
	return c.sendEvents(evs...)
}

// KeyHold presses or releases a named or single-character key by hardware scancode, for held
// movement keys such as WASD and arrow keys.
func (c *Conn) KeyHold(name string, down bool) (bool, error) {
	k := strings.ToLower(name)
	s, ok := namedScans[k]
	if !ok && len(k) == 1 {
		s, ok = charScan(k[0])
	}
	if !ok {
		return false, nil
	}
	return true, c.sendEvents(scanEvent(s.code, s.extended, !down))
}

// Key presses and releases a named key ("enter", "f5", "c") with modifiers held. A lone character
// without modifiers goes as text. It reports whether it knew the key.
func (c *Conn) Key(name string, mods []string) (bool, error) {
	k := strings.ToLower(name)
	s, ok := namedScans[k]
	if !ok && len(k) == 1 {
		if len(mods) == 0 {
			return true, c.Text(name)
		}
		s, ok = charScan(k[0])
	}
	if !ok {
		return false, nil
	}
	var ms []scan
	for _, m := range mods {
		if ss, ok := modScan(m); ok {
			ms = append(ms, ss)
		}
	}
	var evs []event
	for _, m := range ms {
		evs = append(evs, scanEvent(m.code, m.extended, false))
	}
	evs = append(evs, scanEvent(s.code, s.extended, false), scanEvent(s.code, s.extended, true))
	for i := len(ms) - 1; i >= 0; i-- {
		evs = append(evs, scanEvent(ms[i].code, ms[i].extended, true))
	}
	return true, c.sendEvents(evs...)
}
