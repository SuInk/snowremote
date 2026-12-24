//go:build !ios && !js && !windows

package ptymgr

import (
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

type unixPTY struct {
	cmd  *exec.Cmd
	ptmx *os.File

	frontMu sync.Mutex
	front   foreground // what Foreground last found, at frontAt
	frontAt time.Time
}

// ForegroundID is the process group in front of the terminal.
func (u *unixPTY) ForegroundID() int {
	pgid, err := unix.IoctlGetInt(int(u.ptmx.Fd()), unix.TIOCGPGRP)
	if err != nil || pgid <= 0 {
		return 0
	}
	return pgid
}

func (u *unixPTY) cachedForeground(id int) (foreground, bool) {
	u.frontMu.Lock()
	defer u.frontMu.Unlock()
	return u.front, u.front.id == id && time.Since(u.frontAt) < 400*time.Millisecond
}

func (u *unixPTY) cacheForeground(f foreground) {
	u.frontMu.Lock()
	defer u.frontMu.Unlock()
	u.front, u.frontAt = f, time.Now()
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
