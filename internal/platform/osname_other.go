//go:build ios || android || (!darwin && !linux && !windows)

package platform

func systemName() string { return "" }
