package tailnet

import (
	"fmt"
	"net"
	"testing"
)

func TestPickUDPPortDeterministicAndCollisionFree(t *testing.T) {
	dir := "/tmp/anyremote-test-node-alpha"
	p1 := pickUDPPort(dir)
	p2 := pickUDPPort(dir + "/")
	if p1 == 0 {
		t.Skip("no local UDP ports available in sandbox")
	}
	if p1 == 41641 {
		t.Fatalf("pickUDPPort chose system tailscaled port 41641")
	}
	if p1 != p2 {
		t.Fatalf("expected deterministic UDP port for same dir, got %d vs %d", p1, p2)
	}

	// Hold p1 busy on UDP and verify pickUDPPort shifts cleanly to an available neighbor port.
	busy, err := net.ListenPacket("udp", fmt.Sprintf(":%d", p1))
	if err != nil {
		t.Skipf("could not bind :%d for collision check: %v", p1, err)
	}
	defer busy.Close()

	p3 := pickUDPPort(dir)
	if p3 == p1 || p3 == 0 {
		t.Fatalf("expected non-zero shifted UDP port when %d is busy, got %d", p1, p3)
	}
}
