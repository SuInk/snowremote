//go:build windows

package ptymgr

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type winConPTY struct {
	mu        sync.Mutex
	hpc       windows.Handle
	hpcClosed bool

	proc     windows.Handle
	inW      *os.File
	outR     *os.File
	waitDone chan struct{}
	exitCode int
}

func ptyStart(cmdPath string, args []string, cwd string, env []string, cols, rows uint16) (ptyBackend, error) {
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
