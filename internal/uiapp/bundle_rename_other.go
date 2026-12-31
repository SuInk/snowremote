//go:build !darwin || ios

package uiapp

func prepareBundleRename() func() { return nil }
