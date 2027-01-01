//go:build !darwin || ios

package platform

// SetWindowButtonsHidden is a no-op outside macOS.
func SetWindowButtonsHidden(uintptr, bool) {}
