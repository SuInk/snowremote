//go:build darwin && !ios

package platform

import "golang.org/x/sys/unix"

func systemName() string {
	v, err := unix.Sysctl("kern.osproductversion")
	if err != nil || v == "" {
		return "macOS"
	}
	return "macOS " + v
}
