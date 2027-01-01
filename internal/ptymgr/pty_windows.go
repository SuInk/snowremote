//go:build windows

package ptymgr

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type winConPTY struct {
	mu        sync.Mutex
	hpc       windows.Handle
	hpcClosed bool

	proc     windows.Handle
	procPID  uint32
	inW      *os.File
	outR     *os.File
	waitDone chan struct{}
	exitCode int

	frontMu sync.Mutex
	front   foreground // what Foreground last found, at frontAt
	frontAt time.Time
}

func ptyStart(cmdPath string, args []string, cwd string, env []string, cols, rows uint16) (ptyBackend, error) {
	if windows.NewLazySystemDLL("kernel32.dll").NewProc("CreatePseudoConsole").Find() != nil {
		return nil, errors.New("ConPTY requires Windows 10 version 1809 or later")
	}
	resolved := cmdPath
	if lp, err := exec.LookPath(cmdPath); err == nil && lp != "" {
		resolved = lp
	}

	var ptyInR, hostInW windows.Handle
	if err := windows.CreatePipe(&ptyInR, &hostInW, nil, 0); err != nil {
		return nil, fmt.Errorf("conpty input pipe: %w", err)
	}
	var hostOutR, ptyOutW windows.Handle
	if err := windows.CreatePipe(&hostOutR, &ptyOutW, nil, 0); err != nil {
		_ = windows.CloseHandle(ptyInR)
		_ = windows.CloseHandle(hostInW)
		return nil, fmt.Errorf("conpty output pipe: %w", err)
	}

	sz := windows.Coord{X: int16(max(cols, 1)), Y: int16(max(rows, 1))}
	var hpc windows.Handle
	if err := windows.CreatePseudoConsole(sz, ptyInR, ptyOutW, 0, &hpc); err != nil {
		_ = windows.CloseHandle(ptyInR)
		_ = windows.CloseHandle(hostInW)
		_ = windows.CloseHandle(hostOutR)
		_ = windows.CloseHandle(ptyOutW)
		return nil, fmt.Errorf("CreatePseudoConsole: %w", err)
	}
	// ConPTY duplicates the device-side pipe handles; close ours so pipe EOF propagates.
	_ = windows.CloseHandle(ptyInR)
	_ = windows.CloseHandle(ptyOutW)

	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(hostInW)
		_ = windows.CloseHandle(hostOutR)
		return nil, fmt.Errorf("NewProcThreadAttributeList: %w", err)
	}
	defer attrList.Delete()

	// Microsoft ConPTY contract: lpValue for PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE is the HPCON handle value itself.
	if err := attrList.Update(
		windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE,
		unsafe.Pointer(hpc),
		unsafe.Sizeof(hpc),
	); err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(hostInW)
		_ = windows.CloseHandle(hostOutR)
		return nil, fmt.Errorf("UpdateProcThreadAttribute(PSEUDOCONSOLE): %w", err)
	}

	var siEx windows.StartupInfoEx
	siEx.StartupInfo.Cb = uint32(unsafe.Sizeof(siEx))
	// Started again after an update, this program has NUL as its standard input. Without this flag a
	// shell takes that over instead of the pseudo console, reads the end at once and quits.
	siEx.StartupInfo.Flags = windows.STARTF_USESTDHANDLES
	siEx.ProcThreadAttributeList = attrList.List()

	cmdLine, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{resolved}, args...)))
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(hostInW)
		_ = windows.CloseHandle(hostOutR)
		return nil, err
	}
	var cwdPtr *uint16
	if cwd != "" {
		cwdPtr, _ = windows.UTF16PtrFromString(cwd)
	}
	var envPtr *uint16
	if len(env) > 0 {
		block := encodeUTF16EnvBlock(env)
		envPtr = &block[0]
	}

	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT)
	if err := windows.CreateProcess(
		nil,
		cmdLine,
		nil,
		nil,
		false,
		flags,
		envPtr,
		cwdPtr,
		&siEx.StartupInfo,
		&pi,
	); err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(hostInW)
		_ = windows.CloseHandle(hostOutR)
		return nil, fmt.Errorf("CreateProcess(%s): %w", resolved, err)
	}
	_ = windows.CloseHandle(pi.Thread)

	c := &winConPTY{
		hpc:      hpc,
		proc:     pi.Process,
		procPID:  pi.ProcessId,
		inW:      os.NewFile(uintptr(hostInW), "conpty-in"),
		outR:     os.NewFile(uintptr(hostOutR), "conpty-out"),
		waitDone: make(chan struct{}),
	}
	go c.watchProcess()
	return c, nil
}

func (c *winConPTY) watchProcess() {
	_, _ = windows.WaitForSingleObject(c.proc, windows.INFINITE)
	var code uint32
	if err := windows.GetExitCodeProcess(c.proc, &code); err == nil {
		c.exitCode = int(code)
	} else {
		c.exitCode = -1
	}
	_ = windows.CloseHandle(c.proc)
	// Closing the pseudo-console flushes pending VT output and breaks outR so readLoop hits EOF.
	c.closePseudoConsole()
	close(c.waitDone)
}

func (c *winConPTY) closePseudoConsole() {
	c.mu.Lock()
	if !c.hpcClosed && c.hpc != 0 {
		c.hpcClosed = true
		hpc := c.hpc
		c.mu.Unlock()
		windows.ClosePseudoConsole(hpc)
		return
	}
	c.mu.Unlock()
}

func (c *winConPTY) Read(p []byte) (int, error) {
	n, err := c.outR.Read(p)
	if err != nil && (errors.Is(err, syscall.ERROR_BROKEN_PIPE) || errors.Is(err, os.ErrClosed)) {
		return n, io.EOF
	}
	return n, err
}

func (c *winConPTY) Write(p []byte) (int, error) {
	return c.inW.Write(p)
}

func (c *winConPTY) Resize(cols, rows uint16) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hpcClosed || c.hpc == 0 {
		return nil
	}
	return windows.ResizePseudoConsole(c.hpc, windows.Coord{
		X: int16(max(cols, 1)),
		Y: int16(max(rows, 1)),
	})
}

func (c *winConPTY) Wait() int {
	<-c.waitDone
	return c.exitCode
}

func (c *winConPTY) Kill() error {
	select {
	case <-c.waitDone:
	default:
		_ = windows.TerminateProcess(c.proc, 1)
	}
	c.closePseudoConsole()
	_ = c.Close()
	return nil
}

func (c *winConPTY) Close() error {
	c.closePseudoConsole()
	if c.inW != nil {
		_ = c.inW.Close()
	}
	if c.outR != nil {
		_ = c.outR.Close()
	}
	return nil
}

// ForegroundID: Windows has no process groups in front of a console.
func (c *winConPTY) ForegroundID() int { return 0 }

func (c *winConPTY) Foreground() (f foreground) {
	if c.procPID == 0 {
		return f
	}
	c.frontMu.Lock()
	defer c.frontMu.Unlock()
	if time.Since(c.frontAt) < 400*time.Millisecond {
		return c.front
	}

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return f
	}
	defer windows.CloseHandle(snap)

	children := map[uint32][]uint32{}
	exes := map[uint32]string{}
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err == nil {
		for {
			pid := pe.ProcessID
			exes[pid] = windows.UTF16ToString(pe.ExeFile[:])
			children[pe.ParentProcessID] = append(children[pe.ParentProcessID], pid)
			if windows.Process32Next(snap, &pe) != nil {
				break
			}
		}
	}

	running := false
	queue := []uint32{c.procPID}
	seen := map[uint32]bool{c.procPID: true}
	for depth := 0; depth < 4 && len(queue) > 0 && !f.agent; depth++ {
		var next []uint32
		for _, p := range queue {
			for _, child := range children[p] {
				if seen[child] || strings.EqualFold(exes[child], "conhost.exe") {
					continue
				}
				seen[child], running = true, true
				next = append(next, child)
				a, r := classifyArgv([]string{exes[child]})
				f.agent, f.remote = f.agent || a, f.remote || r
			}
		}
		queue = next
	}
	f.remote = f.remote && !f.agent
	f.atPrompt = !running && isWaitingShell([]string{exes[c.procPID]})
	c.front, c.frontAt = f, time.Now()
	return f
}
