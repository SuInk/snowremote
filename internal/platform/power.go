package platform

import (
	"fmt"
	"os/exec"
	"strings"
)

// runPower runs a power command; tests swap it to see what would run without running it.
var runPower = func(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%s: %s", err, msg)
		}
	}
	return err
}

// SetPowerRunner replaces how power commands run, returning the old way (tests).
func SetPowerRunner(f func(name string, args ...string) error) func(name string, args ...string) error {
	old := runPower
	runPower = f
	return old
}
