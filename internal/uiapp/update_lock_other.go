//go:build !darwin && !linux && !windows

package uiapp

import "os"

// Only the supported desktop targets use the updater.
func tryUpdateLock(*os.File) (bool, error) { return true, nil }
