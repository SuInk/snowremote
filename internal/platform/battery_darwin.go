//go:build darwin && !ios

package platform

import (
	"context"
	"os/exec"
	"time"
)

// ReadBattery is this computer's battery; false when it has none, or it can't be read.
func ReadBattery() (Battery, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/pmset", "-g", "batt").Output()
	if err != nil {
		return Battery{}, false
	}
	return parsePmsetBattery(string(out))
}
