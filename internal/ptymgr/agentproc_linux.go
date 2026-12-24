//go:build linux

package ptymgr

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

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
		args := linuxProcArgs(root)
		if isWaitingShell(args) {
			f.atPrompt = true
			return f
		}
		if len(args) > 0 && !isRuntimeWrapper(cleanBinName(args[0])) {
			f.agent, f.remote = classifyArgv(args)
		}
	} else if !linuxIsZombie(f.id) {
		// A job's leader is usually the command itself.
		f.agent, f.remote = classifyArgv(linuxProcArgs(f.id))
	}
	if f.agent || f.remote {
		return f
	}

	// Walk root's descendants up to depth 4 via /proc/<pid>/task/<pid>/children.
	queue := []int{root}
	seen := map[int]bool{root: true}
	for depth := 0; depth < 4 && len(queue) > 0; depth++ {
		var next []int
		for _, p := range queue {
			for _, child := range linuxChildren(p) {
				if seen[child] {
					continue
				}
				seen[child] = true
				next = append(next, child)
				if f.id != root && linuxPGRP(child) != f.id || linuxIsZombie(child) {
					continue // a background job, not reading from the TTY
				}
				a, r := classifyArgv(linuxProcArgs(child))
				if a {
					f.agent, f.remote = true, false
					return f
				}
				f.remote = f.remote || r
			}
		}
		queue = next
	}
	return f
}

func linuxChildren(pid int) []int {
	s := strconv.Itoa(pid)
	raw, err := os.ReadFile("/proc/" + s + "/task/" + s + "/children")
	if err != nil || len(raw) == 0 {
		return nil
	}
	fields := strings.Fields(string(raw))
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		if n, err := strconv.Atoi(f); err == nil && n > 0 {
			out = append(out, n)
		}
	}
	return out
}

func linuxProcArgs(pid int) []string {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil || len(raw) == 0 {
		return nil
	}
	parts := bytes.Split(bytes.TrimRight(raw, "\x00"), []byte{0})
	out := make([]string, 0, min(len(parts), 16))
	for i := 0; i < len(parts) && i < 16; i++ {
		out = append(out, string(parts[i]))
	}
	return out
}

func linuxStatFields(pid int) (state byte, pgrp int) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, 0
	}
	// Format: pid (comm) state ppid pgrp ...
	rparen := bytes.LastIndexByte(raw, ')')
	if rparen < 0 || rparen+2 >= len(raw) {
		return 0, 0
	}
	fields := strings.Fields(string(raw[rparen+2:]))
	if len(fields) < 3 {
		return 0, 0
	}
	state = fields[0][0]
	pgrp, _ = strconv.Atoi(fields[2])
	return state, pgrp
}

func linuxIsZombie(pid int) bool {
	st, _ := linuxStatFields(pid)
	return st == 'Z'
}

func linuxPGRP(pid int) int {
	_, pgrp := linuxStatFields(pid)
	return pgrp
}
