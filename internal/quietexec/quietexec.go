// Package quietexec runs command-line programs from the app without a window of their own.
package quietexec

import "os/exec"

// Command is exec.Command for a program that only computes: on Windows, where each command-line
// program an app starts gets a black console window (which takes the keyboard too), it gets none.
func Command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	hide(cmd)
	return cmd
}
