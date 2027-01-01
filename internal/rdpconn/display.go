package rdpconn

import (
	"encoding/binary"
	"errors"
	"sync"
)

// MS-RDPEDYC version 1, limited to the small, unfragmented control messages
// needed by MS-RDPEDISP. Other dynamic channels are explicitly declined.
const displayName = "Microsoft::Windows::RDS::DisplayControl"

type displayControl struct {
	mu      sync.Mutex
	id      []byte // encoded channel id, retaining the server's field width
	maxArea uint64
}

func (c *Conn) sendDVC(data []byte) error {
	b := binary.LittleEndian.AppendUint32(nil, uint32(len(data)))
	b = binary.LittleEndian.AppendUint32(b, 3) // CHANNEL_FLAG_FIRST | CHANNEL_FLAG_LAST
	return c.sendChannel(c.dvcChannel, append(b, data...))
}

func (c *Conn) handleDVC(packet []byte) error {
	le := binary.LittleEndian
	if len(packet) < 9 || le.Uint32(packet[4:])&3 != 3 || int(le.Uint32(packet)) != len(packet)-8 {
		return nil
	}
	b := packet[8:]
	cmd := b[0] >> 4
	if cmd == 5 && len(b) >= 4 {
		return c.sendDVC([]byte{0x50, 0, 1, 0})
	}
	n := 1 << uint(b[0]&3)
	if n > 4 || len(b) < 1+n {
		return nil
	}
	id, body := b[1:1+n], b[1+n:]
	d := &c.display
	d.mu.Lock()
	defer d.mu.Unlock()
	switch cmd {
	case 1: // CREATE
		status := uint32(0xc0000001)
		if string(body) == displayName+"\x00" && d.id == nil {
			d.id = append([]byte(nil), id...)
			status = 0
		}
		return c.sendDVC(le.AppendUint32(append([]byte(nil), b[:1+n]...), status))
	case 3: // DATA, DISPLAYCONTROL_CAPS_PDU
		if string(id) != string(d.id) || len(body) != 20 || le.Uint32(body) != 5 || le.Uint32(body[4:]) != 20 {
			return nil
		}
		monitors := min(le.Uint32(body[8:]), 1024)
		d.maxArea = uint64(monitors) * uint64(min(le.Uint32(body[12:]), 65536)) * uint64(min(le.Uint32(body[16:]), 65536))
	case 4:
		if string(id) == string(d.id) {
			d.id = nil
			d.maxArea = 0
		}
	}
	return nil
}

func (c *Conn) CanResize() bool {
	c.display.mu.Lock()
	defer c.display.mu.Unlock()
	return c.display.maxArea > 0
}
func (c *Conn) Resize(w, h int) error {
	d := &c.display
	d.mu.Lock()
	defer d.mu.Unlock()
	if w < 200 || h < 200 || w > 8192 || h > 8192 || w%2 != 0 || uint64(w*h) > d.maxArea {
		return errors.New("rdpconn: unsupported monitor size")
	}
	header := byte(0x30)
	if len(d.id) == 2 {
		header++
	} else if len(d.id) == 4 {
		header += 2
	}
	msg := append([]byte{header}, d.id...)
	// Header, layout size/count, then one primary monitor at (0,0).
	for _, field := range []int{2, 56, 40, 1, 1, 0, 0, w, h, w * 254 / 960, h * 254 / 960, 0, 100, 100} {
		msg = binary.LittleEndian.AppendUint32(msg, uint32(field))
	}
	return c.sendDVC(msg)
}
