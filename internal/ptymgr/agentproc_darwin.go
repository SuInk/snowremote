//go:build darwin && !ios

package ptymgr

import (
	"bytes"
	"encoding/binary"

	"golang.org/x/sys/unix"
)

const darwinSZOMB = 5 // zombie process state in ExternProc.P_stat

func (u *unixPTY) Foreground() foreground {
	if u.ptmx == nil || u.cmd == nil || u.cmd.Process == nil {
		return foreground{}
	}
	root := u.cmd.Process.Pid
	f := foreground{id: u.ForegroundID()}
	if f.id == 0 {
		f.id = root
	}
	if c, ok := u.cachedForeground(f.id); ok {
		return c
	}
	defer func() { u.cacheForeground(f) }()

	if f.id == root {
		// The shell itself, unless it was replaced by a program (exec) or runs one without job control.
		args := darwinProcArgs(root)
		if isWaitingShell(args) {
			f.atPrompt = true
			return f
		}
		if len(args) > 0 && !isRuntimeWrapper(cleanBinName(args[0])) {
			f.agent, f.remote = classifyArgv(args)
		}
	} else {
		// A job's leader is usually the command itself.
		f.agent, f.remote = classifyArgv(darwinProcArgs(f.id))
	}
	if f.agent || f.remote {
		return f
	}
	// The rest of the group: what wrapper scripts and shells without job control started.
	if procs, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", f.id); err == nil {
		for i := range procs {
			pid := int(procs[i].Proc.P_pid)
			if procs[i].Proc.P_stat == darwinSZOMB || pid <= 0 || pid == root {
				continue
			}
			a, r := classifyArgv(darwinProcArgs(pid))
			if a {
				f.agent, f.remote = true, false
				return f
			}
			f.remote = f.remote || r
		}
	}
	return f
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
