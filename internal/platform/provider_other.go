//go:build (!darwin || ios) && (!linux || android) && !windows

package platform

import (
	"os"
	"runtime"
)

// RunHelper returns at once: there are no helpers here.
func RunHelper(args []string) {}

// SettleDisplays has nothing to do here: only a Mac shows a phone-shaped screen.
func SettleDisplays() {}

func NewProvider() (Provider, error) {
	hasGUI := false
	if runtime.GOOS == "windows" {
		hasGUI = true
	} else if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "" {
		hasGUI = true
	}
	return &fallbackProvider{hasGUI: hasGUI}, nil
}
