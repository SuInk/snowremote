package rdpconn

import (
	"bytes"
	"encoding/binary"
	"net"
	"testing"
)

type displayWriter struct {
	net.Conn
	wire bytes.Buffer
}

func (w *displayWriter) Write(b []byte) (int, error) { return w.wire.Write(b) }

func TestDisplayControl(t *testing.T) {
	sc := append(capSet(0x0c01, make([]byte, 8)), capSet(0x0c03, []byte{0xeb, 3, 1, 0, 0xec, 3, 0, 0})...)
	io, dvc := serverChannels(sc)
	if io != 1003 || dvc != 1004 {
		t.Fatal(io, dvc)
	}
	w := &displayWriter{}
	c := Conn{c: w, userID: 1007, ioChannel: io, dvcChannel: dvc}
	if c.CanResize() || c.Resize(800, 1200) == nil {
		t.Fatal("unnegotiated resize")
	}
	le := binary.LittleEndian
	send := func(data []byte) {
		t.Helper()
		w.wire.Reset()
		hdr := le.AppendUint32(nil, uint32(len(data)))
		hdr = le.AppendUint32(hdr, 3)
		if err := c.handleDVC(append(hdr, data...)); err != nil {
			t.Fatal(err)
		}
	}
	send([]byte{0x50, 0, 3, 0})
	if !bytes.HasSuffix(w.wire.Bytes(), []byte{0x50, 0, 1, 0}) {
		t.Fatal("capabilities")
	}
	send(append([]byte{0x10, 7}, []byte(displayName+"\x00")...))
	if !bytes.HasSuffix(w.wire.Bytes(), []byte{0x10, 7, 0, 0, 0, 0}) {
		t.Fatal("create")
	}
	caps := []byte{0x30, 7}
	for _, n := range []uint32{5, 20, 1, 1920, 1920} {
		caps = le.AppendUint32(caps, n)
	}
	send(caps)
	if !c.CanResize() || c.Resize(599, 1280) == nil || c.Resize(4096, 4096) == nil {
		t.Fatal("limits")
	}
	if err := c.Resize(600, 1280); err != nil {
		t.Fatal(err)
	}
	b := w.wire.Bytes()
	if len(b) < 58 || binary.BigEndian.Uint16(b[10:]) != dvc {
		t.Fatal("wrong channel")
	}
	msg := b[len(b)-58:]
	if msg[0] != 0x30 || msg[1] != 7 || le.Uint32(msg[2:]) != 2 || le.Uint32(msg[6:]) != 56 || le.Uint32(msg[30:]) != 600 || le.Uint32(msg[34:]) != 1280 {
		t.Fatal("layout")
	}
	send([]byte{0x40, 7})
	if c.CanResize() {
		t.Fatal("kept closed channel")
	}
}
