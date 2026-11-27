//go:build ios || js || windows

package ptymgr

import (
	"errors"
	"os"
	"os/exec"
)

func ptySetsize(_ *os.File, _, _ uint16) error {
	return nil
}

func ptyStartWithSize(_ *exec.Cmd, _, _ uint16) (*os.File, error) {
	return nil, errors.New("local PTY host is not supported on mobile/web client targets")
}
