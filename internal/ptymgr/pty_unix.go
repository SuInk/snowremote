//go:build !ios && !js && !windows

package ptymgr

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/creack/pty"
)

type unixPTY struct {
	cmd  *exec.Cmd
	ptmx *os.File

	agentMu                   sync.Mutex
	agentPGID                 int
	agentAt                   time.Time
	cachedAgent, cachedRemote bool
}

func ptyStart(cmdPath string, args []string, cwd string, env []string, cols, rows uint16) (ptyBackend, error) {
	cmd := exec.Command(cmdPath, args...)
	cmd.Dir = cwd
	cmd.Env = env
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return nil, err
	}
	return &unixPTY{cmd: cmd, ptmx: ptmx}, nil
}

func (u *unixPTY) Read(p []byte) (int, error)  { return u.ptmx.Read(p) }
func (u *unixPTY) Write(p []byte) (int, error) { return u.ptmx.Write(p) }

func (u *unixPTY) Resize(cols, rows uint16) error {
	return pty.Setsize(u.ptmx, &pty.Winsize{Cols: cols, Rows: rows})
}

func (u *unixPTY) Wait() int {
	if err := u.cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		return -1
	}
	return 0
}

func (u *unixPTY) Kill() error {
	_ = u.ptmx.Close()
	if u.cmd != nil && u.cmd.Process != nil {
		return u.cmd.Process.Kill()
	}
	return nil
}

func (u *unixPTY) Close() error {
	return u.ptmx.Close()
}
