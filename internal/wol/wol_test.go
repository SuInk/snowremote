package wol

import (
	"bytes"
	"net"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestMagicPacket(t *testing.T) {
	p, err := MagicPacket("02:11:22:33:44:55")
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xFF}, 6)) {
		t.Fatalf("header: % x", p[:12])
	}
	mac := []byte{0x02, 0x11, 0x22, 0x33, 0x44, 0x55}
	for i := 0; i < 16; i++ {
		if !bytes.Equal(p[6+i*6:12+i*6], mac) {
			t.Fatalf("repeat %d: % x", i, p[6+i*6:12+i*6])
		}
	}
	if _, err := MagicPacket("not a mac"); err == nil {
		t.Fatal("a bad MAC was taken")
	}
}

// Send sends each packet three times, to every address of the target.
func TestSendReachesListener(t *testing.T) {
	ln, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	old := dest
	dest = func(protocol.WakeTarget) []string { return []string{ln.LocalAddr().String()} }
	defer func() { dest = old }()

	n, err := Send([]protocol.WakeTarget{{MAC: "02:11:22:33:44:55"}})
	if err != nil || n != 3 {
		t.Fatalf("sent %d, %v", n, err)
	}
	want, _ := MagicPacket("02:11:22:33:44:55")
	buf := make([]byte, 200)
	for i := 0; i < 3; i++ {
		_ = ln.SetReadDeadline(time.Now().Add(2 * time.Second))
		k, _, err := ln.ReadFromUDP(buf)
		if err != nil || !bytes.Equal(buf[:k], want) {
			t.Fatalf("packet %d: %v % x", i, err, buf[:k])
		}
	}
	if _, err := Send([]protocol.WakeTarget{{MAC: "zz"}}); err == nil {
		t.Fatal("no error with nothing sent")
	}
}

func TestOwnTargets(t *testing.T) {
	for _, tg := range Targets() {
		if _, err := MagicPacket(tg.MAC); err != nil || net.ParseIP(tg.Broadcast).To4() == nil {
			t.Fatalf("bad target %+v", tg)
		}
	}
}
