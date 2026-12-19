//go:build !darwin

package wol

import (
	"os"
	"strings"
)

// isWired: on Linux an interface with a wireless directory is Wi-Fi.
func isWired(name string) bool {
	if _, err := os.Stat("/sys/class/net/" + name + "/wireless"); err == nil {
		return false
	}
	return !strings.HasPrefix(name, "wl")
}

// Ready: whether a PC wakes is up to its firmware and driver; it can't be read here.
func Ready() bool { return true }
