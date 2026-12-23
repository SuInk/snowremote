//go:build !darwin || ios

package devname

func systemName() string { return "" }
