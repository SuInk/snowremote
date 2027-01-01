package vncconn

import (
	"encoding/binary"
	"errors"
	"image"
	"io"
)

// ExtendedDesktopSize is both the capability advertisement and the response
// to SetDesktopSize. Never collapse a shared multi-monitor layout to one head.
const encExtendedDesktopSize = -308

type desktopLayout struct {
	single    bool
	id, flags uint32
	denied    bool
}

func (v *Conn) extendedSize(reason, result, w, h uint16) (bool, error) {
	var header [4]byte
	if _, err := io.ReadFull(v.r, header[:]); err != nil {
		return false, err
	}
	screens := make([]byte, int(header[0])*16)
	if _, err := io.ReadFull(v.r, screens); err != nil {
		return false, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if reason == 1 && result != 0 {
		v.layout.denied = true
		return false, nil
	}
	if w == 0 || h == 0 || int64(w)*int64(h) > 64<<20 {
		return false, errors.New("vncconn: invalid extended desktop size")
	}
	v.layout = desktopLayout{}
	if len(screens) == 16 && binary.BigEndian.Uint32(screens[4:]) == 0 && binary.BigEndian.Uint16(screens[8:]) == w && binary.BigEndian.Uint16(screens[10:]) == h {
		v.layout = desktopLayout{single: true, id: binary.BigEndian.Uint32(screens), flags: binary.BigEndian.Uint32(screens[12:])}
	}
	bounds := image.Rect(0, 0, int(w), int(h))
	if v.fb.Rect == bounds {
		return false, nil
	}
	v.fb = image.NewRGBA(bounds)
	return true, nil
}

func (v *Conn) CanResize() bool    { v.mu.Lock(); defer v.mu.Unlock(); return v.layout.single }
func (v *Conn) ResizeDenied() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.layout.denied }
func (v *Conn) Resize(w, h int) error {
	v.mu.Lock()
	l := v.layout
	v.layout.denied = false
	v.mu.Unlock()
	if !l.single || w < 1 || h < 1 || w > 65535 || h > 65535 || int64(w)*int64(h) > 64<<20 {
		return errors.New("vncconn: unsupported screen layout")
	}
	var b [24]byte
	b[0], b[6] = 251, 1
	binary.BigEndian.PutUint16(b[2:], uint16(w))
	binary.BigEndian.PutUint16(b[4:], uint16(h))
	binary.BigEndian.PutUint32(b[8:], l.id)
	copy(b[16:20], b[2:6])
	binary.BigEndian.PutUint32(b[20:], l.flags)
	return v.write(b[:])
}
