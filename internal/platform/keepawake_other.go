//go:build !windows

package platform

// KeepSystemAwake is Windows only: the Mac uses caffeinate and Linux systemd-inhibit (uiapp).
func KeepSystemAwake(on bool) {}
