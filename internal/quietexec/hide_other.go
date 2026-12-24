//go:build !windows

package quietexec

import "os/exec"

func hide(*exec.Cmd) {}
