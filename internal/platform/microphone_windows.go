//go:build windows

package platform

import (
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"

	"anyremote/internal/platform/micstream"
)

// Windows does not let a user-mode app register a new WASAPI recording
// endpoint. Use an existing paired virtual cable, or an account-local WAV
// pipe for agents with stream support. Never choose WAVE_MAPPER.
const WindowsMicPipe = `\\.\pipe\AnyRemoteMic`

func openDesktopMic(rate int) (micSink, error) {
	if id, name, status := findCable(); status == micstream.CableReady {
		return openCable(id, name, rate)
	}
	return openMicPipe(rate)
}

func openMicPipe(rate int) (micSink, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	listener, err := winio.ListenPipe(WindowsMicPipe, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + u.User.Sid.String() + ")",
		OutputBufferSize:   8192,
	})
	if err != nil {
		return nil, fmt.Errorf("无法创建 Windows 本机麦克风管道：%w", err)
	}
	return &pipeMic{micstream.New(listener, rate)}, nil
}

type pipeMic struct{ *micstream.Broadcast }

func (*pipeMic) route() string          { return "pipe" }
func (m *pipeMic) write(p []byte) error { return m.Write(p) }
func (m *pipeMic) close()               { m.Close() }

var (
	micWinMM     = windows.NewLazySystemDLL("winmm.dll")
	micInCount   = micWinMM.NewProc("waveInGetNumDevs")
	micOutCount  = micWinMM.NewProc("waveOutGetNumDevs")
	micInCaps    = micWinMM.NewProc("waveInGetDevCapsW")
	micOutCaps   = micWinMM.NewProc("waveOutGetDevCapsW")
	micOpen      = micWinMM.NewProc("waveOutOpen")
	micPrepare   = micWinMM.NewProc("waveOutPrepareHeader")
	micWrite     = micWinMM.NewProc("waveOutWrite")
	micReset     = micWinMM.NewProc("waveOutReset")
	micUnprepare = micWinMM.NewProc("waveOutUnprepareHeader")
	micClose     = micWinMM.NewProc("waveOutClose")
)

type waveCaps struct {
	mid, pid           uint16
	version            uint32
	name               [32]uint16
	formats            uint32
	channels, reserved uint16
	support            uint32 // output only
}

func waveName(proc *windows.LazyProc, id uintptr) string {
	var caps waveCaps
	size := unsafe.Sizeof(caps)
	if proc == micInCaps {
		size -= 4
	}
	if rc, _, _ := proc.Call(id, uintptr(unsafe.Pointer(&caps)), size); rc != 0 {
		return ""
	}
	return windows.UTF16ToString(caps.name[:])
}

func waveNames(count, caps *windows.LazyProc) []string {
	n, _, _ := count.Call()
	names := make([]string, uint32(n))
	for i := range names {
		names[i] = waveName(caps, uintptr(i))
	}
	return names
}

// WindowsCableStatus only enumerates names. No recording or playback is started.
func WindowsCableStatus() micstream.CableStatus {
	_, _, status := findCable()
	return status
}

func findCable() (uintptr, string, micstream.CableStatus) {
	if micWinMM.Load() != nil {
		return 0, "", micstream.CableAbsent
	}
	playback := waveNames(micOutCount, micOutCaps)
	id, status := micstream.MatchCable(playback, waveNames(micInCount, micInCaps))
	if status != micstream.CableReady {
		return 0, "", status
	}
	return uintptr(id), playback[id], status
}

type wavePCM struct {
	format, channels     uint16
	rate, bytesPerSecond uint32
	align, bits, extra   uint16
}
type micHeader struct {
	data             uintptr
	length, recorded uint32
	user             uintptr
	flags, loops     uint32
	next, reserved   uintptr
}
type cableBlock struct {
	header micHeader
	pcm    []byte
	queued bool
}
type cableMic struct {
	handle       uintptr
	pins         runtime.Pinner
	blocks       [8]cableBlock
	next         int
	blockedSince time.Time
}

func openCable(id uintptr, name string, rate int) (micSink, error) {
	m := &cableMic{}
	format := wavePCM{1, 1, uint32(rate), uint32(rate * 2), 2, 16, 0}
	rc, _, _ := micOpen.Call(uintptr(unsafe.Pointer(&m.handle)), id, uintptr(unsafe.Pointer(&format)), 0, 0, 0)
	if rc != 0 {
		return nil, fmt.Errorf("无法打开 CABLE Input（WinMM %d）", rc)
	}
	if waveName(micOutCaps, m.handle) != name {
		m.close()
		return nil, errors.New("虚拟音频设备已切换，请在手机上重新点「说话」")
	}
	// WinMM retains these pointers until reset/unprepare. Pin both the
	// headers and backing arrays, and reuse the same bounded set of blocks.
	for i := range m.blocks {
		b := &m.blocks[i]
		b.pcm = make([]byte, 32768)
		m.pins.Pin(&b.header)
		m.pins.Pin(&b.pcm[0])
		b.header.data = uintptr(unsafe.Pointer(&b.pcm[0]))
		b.header.length = uint32(len(b.pcm))
		rc, _, _ = micPrepare.Call(m.handle, uintptr(unsafe.Pointer(&b.header)), unsafe.Sizeof(b.header))
		if rc != 0 {
			m.close()
			return nil, fmt.Errorf("虚拟音频设备初始化失败（WinMM %d）", rc)
		}
	}
	return m, nil
}
func (*cableMic) route() string { return "cable" }
func (m *cableMic) write(p []byte) error {
	b := &m.blocks[m.next]
	// WHDR_DONE. Never overwrite a buffer still held by the audio system.
	if b.queued && atomic.LoadUint32(&b.header.flags)&1 == 0 {
		// A short backlog drops frames. A stalled driver must end the stream
		// so the phone does not keep showing an active but silent microphone.
		if m.blockedSince.IsZero() {
			m.blockedSince = time.Now()
		} else if time.Since(m.blockedSince) >= 3*time.Second {
			return errors.New("CABLE Input 无响应，请检查声音设置后，在手机上重新点「说话」")
		}
		return nil
	}
	m.blockedSince = time.Time{}
	b.header.length = uint32(copy(b.pcm, p))
	rc, _, _ := micWrite.Call(m.handle, uintptr(unsafe.Pointer(&b.header)), unsafe.Sizeof(b.header))
	if rc != 0 {
		return fmt.Errorf("CABLE Input 已断开（WinMM %d）", rc)
	}
	b.queued = true
	m.next = (m.next + 1) % len(m.blocks)
	return nil
}
func (m *cableMic) close() {
	micReset.Call(m.handle)
	for i := range m.blocks {
		h := &m.blocks[i].header
		if atomic.LoadUint32(&h.flags)&2 != 0 {
			micUnprepare.Call(m.handle, uintptr(unsafe.Pointer(h)), unsafe.Sizeof(*h))
		}
	}
	micClose.Call(m.handle)
	m.pins.Unpin()
}
