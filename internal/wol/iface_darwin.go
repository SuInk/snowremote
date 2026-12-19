//go:build darwin

package wol

import (
	"os/exec"
	"strings"
	"sync"
)

var (
	wiFiOnce sync.Once
	wiFi     map[string]bool
)

// isWired: Wi-Fi interfaces from networksetup; the rest with a MAC are Ethernet (built in, USB, Thunderbolt).
func isWired(name string) bool {
	wiFiOnce.Do(func() {
		wiFi = map[string]bool{}
		out, _ := exec.Command("networksetup", "-listallhardwareports").Output()
		var port string
		for _, ln := range strings.Split(string(out), "\n") {
			if v, ok := strings.CutPrefix(ln, "Hardware Port: "); ok {
				port = v
			} else if v, ok := strings.CutPrefix(ln, "Device: "); ok && (port == "Wi-Fi" || port == "AirPort") {
				wiFi[strings.TrimSpace(v)] = true
			}
		}
	})
	return !wiFi[name]
}

// Ready says whether the Mac wakes for network access (pmset womp).
func Ready() bool {
	out, err := exec.Command("pmset", "-g").Output()
	if err != nil {
		return false
	}
	for _, ln := range strings.Split(string(out), "\n") {
		f := strings.Fields(ln)
		if len(f) == 2 && f[0] == "womp" {
			return f[1] == "1"
		}
	}
	return false
}
