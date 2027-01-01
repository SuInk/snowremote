//go:build linux && !android

package platform

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"anyremote/internal/protocol"
)

// Keep a single virtual pointer for the seat. A short-lived process per event
// removes the device between press and release, losing grabs on headless seats.
// Only use wl_display, wl_registry and version 1 of wlr-virtual-pointer.
// https://github.com/swaywm/wlr-protocols/blob/master/unstable/wlr-virtual-pointer-unstable-v1.xml
type wlPointer struct {
	net.Conn
	keyboard    bool
	scrollCarry [2]float64
}

func wlRequest(dst []byte, object, opcode uint32, args ...uint32) []byte {
	dst = binary.NativeEndian.AppendUint32(dst, object)
	dst = binary.NativeEndian.AppendUint32(dst, uint32(8+len(args)*4)<<16|opcode)
	for _, a := range args {
		dst = binary.NativeEndian.AppendUint32(dst, a)
	}
	return dst
}

func (p *wlPointer) roundtrip(request []byte, callback uint32, global func(uint32, string)) error {
	if err := p.SetDeadline(time.Now().Add(time.Second)); err != nil {
		return err
	}
	// wl_display.sync, also drains registry events and detects protocol errors.
	if _, err := p.Write(wlRequest(request, 1, 0, callback)); err != nil {
		return err
	}
	for {
		var hdr [8]byte
		if _, err := io.ReadFull(p, hdr[:]); err != nil {
			return err
		}
		id, word := binary.NativeEndian.Uint32(hdr[:]), binary.NativeEndian.Uint32(hdr[4:])
		n := int(word >> 16)
		if n < 8 || n%4 != 0 {
			return errors.New("invalid Wayland message length")
		}
		body := make([]byte, n-8)
		if _, err := io.ReadFull(p, body); err != nil {
			return err
		}
		if uint16(word) != 0 {
			continue
		}
		switch id {
		case 1:
			return errors.New("Wayland compositor rejected virtual pointer")
		case callback:
			return nil
		case 2: // wl_registry.global(name, interface, version)
			if global != nil && len(body) >= 12 {
				size := binary.NativeEndian.Uint32(body[4:])
				if size > 0 && size <= uint32(len(body)-12) {
					global(binary.NativeEndian.Uint32(body), string(body[8:8+size-1]))
				}
			}
		}
	}
}

func openWLPointer(display string) (*wlPointer, bool) {
	if !filepath.IsAbs(display) {
		runtime := os.Getenv("XDG_RUNTIME_DIR")
		if !filepath.IsAbs(runtime) {
			return nil, false
		}
		display = filepath.Join(runtime, display)
	}
	c, err := net.DialTimeout("unix", display, time.Second)
	if err != nil {
		return nil, false
	}
	p := &wlPointer{Conn: c}
	const manager = "zwlr_virtual_pointer_manager_v1"
	var name uint32
	// IDs: display 1, registry 2, first sync 3, manager 4, pointer 5.
	err = p.roundtrip(wlRequest(nil, 1, 1, 2), 3, func(id uint32, iface string) {
		switch iface {
		case manager:
			name = id
		case "zwp_virtual_keyboard_manager_v1":
			p.keyboard = true
		}
	})
	if err != nil || name == 0 {
		c.Close()
		return nil, p.keyboard
	}
	args := []uint32{name, uint32(len(manager) + 1)}
	for s := []byte(manager + "\x00\x00\x00\x00"); len(s) >= 4; s = s[4:] {
		args = append(args, binary.NativeEndian.Uint32(s))
	}
	req := wlRequest(nil, 2, 0, append(args, 1, 4)...)
	req = wlRequest(req, 4, 0, 0, 5) // default seat
	if err = p.roundtrip(req, 6, nil); err != nil {
		c.Close()
		return nil, p.keyboard
	}
	return p, p.keyboard
}

func (p *wlPointer) send(ev protocol.InputEvent, x, y, w, h int) error {
	now := uint32(time.Now().UnixMilli())
	b := wlRequest(nil, 5, 1, now, uint32(x), uint32(y), uint32(w), uint32(h))
	switch ev.Kind {
	case protocol.InputMouseDown, protocol.InputMouseUp:
		var pressed uint32
		if ev.Kind == protocol.InputMouseDown {
			pressed = 1
		}
		b = wlRequest(b, 5, 2, now, 0x110+uint32(min(2, max(0, ev.Button))), pressed)
	case protocol.InputMouseScroll:
		b = wlRequest(b, 5, 5, 0) // axis_source: wheel
		for axis, v := range []float64{ev.DeltaY, ev.DeltaX} {
			steps, carry := x11WheelClicks(-v, p.scrollCarry[axis])
			p.scrollCarry[axis] = carry
			if steps != 0 {
				// axis_discrete requires both a 24.8 fixed distance and wheel steps.
				b = wlRequest(b, 5, 7, now, uint32(axis), uint32(steps*10*256), uint32(steps))
			}
		}
	}
	// No pointer events flow back to this object. Avoid waiting for a round
	// trip on each move. Registry changes are drained on the next button.
	b = wlRequest(b, 5, 4)
	if ev.Kind == protocol.InputMouseDown || ev.Kind == protocol.InputMouseUp {
		return p.roundtrip(b, 7, nil)
	}
	if err := p.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
		return err
	}
	_, err := p.Write(b)
	return err
}
