//go:build !darwin

package transport

const bindsInterface = false

// Windows sends from an address through its interface anyway; Android and Linux leave it to root.
func bindInterface(uintptr, int, bool) {}
