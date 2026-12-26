package host

import (
	"testing"
	"time"
)

func TestSystemStats(t *testing.T) {
	var s systemStats
	got := s.now()
	if got.CPU < 0 || got.CPU > 100 || got.Cores < 1 || got.MemTotal == 0 || got.MemUsed == 0 || got.MemUsed > got.MemTotal ||
		got.DiskTotal == 0 || got.DiskUsed > got.DiskTotal {
		t.Errorf("%+v", got)
	}
	if began := time.Now(); s.now() != got || time.Since(began) > statsFirst {
		t.Error("asked again at once, it measured again")
	}

	at := time.Now()
	from := statsCount{at: at, busy: 10, all: 100, down: 1000, up: 500, interfaces: 1}
	cpu, down, up := statsBetween(from, statsCount{at: at.Add(2 * time.Second), busy: 13, all: 112, down: 5000, up: 500, interfaces: 1})
	if cpu != 25 || down != 2000 || up != 0 {
		t.Errorf("%v%%, %v down, %v up", cpu, down, up)
	}
	// A counter that began anew, or another interface, is no traffic.
	if _, down, up = statsBetween(from, statsCount{at: at.Add(time.Second), down: 10, up: 900, interfaces: 1}); down != 0 || up != 400 {
		t.Errorf("began anew: %v down, %v up", down, up)
	}
	if _, down, _ = statsBetween(from, statsCount{at: at.Add(time.Second), down: 1 << 40, interfaces: 2}); down != 0 {
		t.Errorf("another interface: %v down", down)
	}
	for name, real := range map[string]bool{"en0": true, "eth0": true, "wlan0": true, "Wi-Fi": true, "Local Area Connection": true,
		"lo0": false, "utun3": false, "Tailscale": false, "vEthernet (WSL)": false, "Loopback Pseudo-Interface 1": false, "docker0": false} {
		if realInterface(name) != real {
			t.Errorf("%s: %v", name, !real)
		}
	}
}
