//go:build darwin || linux

package uiapp

import (
	"os/exec"
	"strconv"
	"syscall"
)

// startWatchdog starts the watchdog in a session of its own, so that it
// outlives the app quitting to relaunch.
func startWatchdog(p pendingUpdate) error {
	cmd := exec.Command("/bin/sh", "-c", watchdogScript, "anyremote-update-watchdog",
		p.Bundle, p.Backup, healthyMarker(p.To), p.To, updatePath("update-failed.log"), strconv.Itoa(watchdogWait))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
