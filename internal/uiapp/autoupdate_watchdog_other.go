//go:build !darwin && !linux

package uiapp

import "errors"

func startWatchdog(pendingUpdate) error { return errors.New("no watchdog on this system") }
