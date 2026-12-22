//go:build darwin && !ios

package ptymgr

import (
	"bytes"
	"encoding/binary"
	"time"

	"golang.org/x/sys/unix"
)

const darwinSZOMB = 5 // zombie process state in ExternProc.P_stat

func (u *unixPTY) AgentActive() (agent, remote bool) {
	if u.ptmx == nil || u.cmd == nil || u.cmd.Process == nil {
		return false, false
	}
	rootPID := u.cmd.Process.Pid
	fgPGID, err := unix.IoctlGetInt(int(u.ptmx.Fd()), unix.TIOCGPGRP)
	if err != nil || fgPGID <= 0 {
		fgPGID = rootPID
	}

	now := time.Now()
	u.agentMu.Lock()
	if fgPGID == u.agentPGID && now.Sub(u.agentAt) < 400*time.Millisecond {
		a, r := u.cachedAgent, u.cachedRemote
		u.agentMu.Unlock()
		return a, r
	}
	u.agentMu.Unlock()

	// Fast path: when an interactive shell puts a foreground job in its own process group, the
	// process group leader (PID == fgPGID) is usually the command itself.
	if fgPGID != rootPID {
		if args := darwinProcArgs(fgPGID); len(args) > 0 {
			a, r := classifyArgv(args)
			if a || r {
				u.storeAgentCache(fgPGID, now, a, r)
				return a, r
			}
		}
	}

	// Inspect all processes in the PTY's foreground process group (catches wrapper scripts and
	// non-job-control shells whose children share rootPID's process group).
	if procs, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", fgPGID); err == nil {
		for i := range procs {
			if procs[i].Proc.P_stat == darwinSZOMB {
				continue
			}
			pid := int(procs[i].Proc.P_pid)
			if pid <= 0 || pid == rootPID {
				continue
			}
			if a, r := classifyArgv(darwinProcArgs(pid)); a {
				u.storeAgentCache(fgPGID, now, true, false)
				return true, false
			} else if r {
				remote = true
			}
		}
	}
	u.storeAgentCache(fgPGID, now, false, remote)
	return false, remote
}

func (u *unixPTY) storeAgentCache(pgid int, at time.Time, agent, remote bool) {
	u.agentMu.Lock()
	u.agentPGID = pgid
	u.agentAt = at
	u.cachedAgent = agent
	u.cachedRemote = remote
	u.agentMu.Unlock()
}

// darwinProcArgs reads a process's argv via sysctl kern.procargs2 without spawning any subprocess.
func darwinProcArgs(pid int) []string {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	return parseDarwinProcArgs2(raw, err)
}

func parseDarwinProcArgs2(raw []byte, err error) []string {
	if err != nil || len(raw) < 5 {
		return nil
	}
	argc := int(int32(binary.LittleEndian.Uint32(raw[:4])))
	if argc <= 0 || argc > 256 {
		return nil
	}
	p := raw[4:]
	// Skip exec_path and any alignment NUL bytes after it.
	nul := bytes.IndexByte(p, 0)
	if nul < 0 {
		return nil
	}
	execPath := string(p[:nul])
	p = p[nul:]
	for len(p) > 0 && p[0] == 0 {
		p = p[1:]
	}
	args := make([]string, 0, min(argc, 16))
	for len(p) > 0 && len(args) < argc && len(args) < 16 {
		end := bytes.IndexByte(p, 0)
		if end < 0 {
			args = append(args, string(p))
			break
		}
		args = append(args, string(p[:end]))
		p = p[end+1:]
	}
	if len(args) == 0 && execPath != "" {
		return []string{execPath}
	}
	return args
}
