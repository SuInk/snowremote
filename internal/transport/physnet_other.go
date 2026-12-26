//go:build !darwin

package transport

// Windows sends from an address through its interface anyway; Android and Linux leave it to root.
func bindInterface(uintptr, int, bool) {}
