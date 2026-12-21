//go:build ios || js

package ptymgr

import "errors"

func ptyStart(cmdPath string, args []string, cwd string, env []string, cols, rows uint16) (ptyBackend, error) {
	return nil, errors.New("local PTY host is not supported on mobile/web client targets")
}
