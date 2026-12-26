package transport

import (
	"net"
	"testing"
	"time"
)

// Sockets on this machine's own addresses reach each other, bound to their interface.
func TestPhysNetReachesTheLocalNetwork(t *testing.T) {
	ips := physicalIPv4()
	if len(ips) == 0 {
		t.Skip("no network")
	}
	n, err := newPhysNet()
	if err != nil {
		t.Fatal(err)
	}
	if interfaceOf(ips[0]) == 0 {
		t.Fatalf("no interface has %v", ips[0])
	}
	a, err := n.ListenUDP("udp4", &net.UDPAddr{IP: ips[0]})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := n.ListenUDP("udp4", &net.UDPAddr{IP: ips[0]})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if _, err := a.WriteTo([]byte("hi"), b.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	_ = b.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 8)
	if k, from, err := b.ReadFrom(buf); err != nil || string(buf[:k]) != "hi" || from.String() != a.LocalAddr().String() {
		t.Fatalf("got %q from %v, %v", buf[:k], from, err)
	}
}

func TestInterfaceOfAStranger(t *testing.T) {
	if i := interfaceOf(net.IPv4(203, 0, 113, 1)); i != 0 {
		t.Fatalf("interface %d has it", i)
	}
	if stayOn(0) != nil {
		t.Fatal("a socket is held to no interface")
	}
}
