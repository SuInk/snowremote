//go:build linux

package ptymgr

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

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

	checkPID := func(pid int) (a, r bool) {
		if pid <= 0 || pid == rootPID || linuxIsZombie(pid) {
			return false, false
		}
		return classifyArgv(linuxProcArgs(pid))
	}

	if fgPGID != rootPID {
		if a, r := checkPID(fgPGID); a {
			u.storeAgentCache(fgPGID, now, true, false)
			return true, false
		} else if r {
			remote = true
		}
	}

	// Walk descendants of rootPID up to depth 4 via /proc/<pid>/task/<pid>/children.
	queue := []int{rootPID}
	seen := map[int]bool{rootPID: true}
	for depth := 0; depth < 4 && len(queue) > 0; depth++ {
		var next []int
		for _, p := range queue {
			for _, child := range linuxChildren(p) {
				if seen[child] {
					continue
				}
				seen[child] = true
				next = append(next, child)
				if fgPGID != rootPID && linuxPGRP(child) != fgPGID {
					continue // background job, not reading from the TTY
				}
				if a, r := checkPID(child); a {
					u.storeAgentCache(fgPGID, now, true, false)
					return true, false
				} else if r {
					remote = true
				}
			}
		}
		queue = next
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
