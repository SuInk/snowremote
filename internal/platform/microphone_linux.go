//go:build linux && !android

package platform

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jfreymuth/pulse/proto"
	"golang.org/x/sys/unix"
)

// With a standalone PulseAudio daemon use a dedicated pipe source.
// PipeWire hosts use an application-owned native stream instead.
type pulseMic struct {
	client    *proto.Client
	conn      net.Conn
	dir, fifo string
	fd        int
	module    uint32
	loaded    bool
}

func openDesktopMic(rate int) (micSink, error) {
	base := fmt.Sprintf("/run/user/%d", os.Getuid())
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		base = dir
	}
	server := strings.TrimPrefix(os.Getenv("PULSE_SERVER"), "unix:")
	if server == "" {
		server = filepath.Join(base, "pulse", "native")
	}
	// Only talk to a local UNIX socket. Neither the cookie nor the path of a
	// private FIFO should be sent over TCP, even with a custom PULSE_SERVER.
	if !filepath.IsAbs(server) || strings.ContainsAny(server, " \t\r\n") {
		return nil, errors.New("手机麦克风需要本机的 PipeWire 或 PulseAudio 会话")
	}
	client, conn, err := proto.Connect("unix:" + server)
	if err != nil {
		// Native PipeWire does not require the PulseAudio compatibility layer.
		if os.Getenv("PULSE_SERVER") == "" {
			if _, e := os.Stat(filepath.Join(base, "pipewire-0")); e == nil || os.Getenv("PIPEWIRE_REMOTE") != "" {
				return openPipeWire(rate)
			}
		}
		return nil, errors.New("请在运行 PipeWire 或 PulseAudio 的 Linux 桌面用户会话中启动 SnowRemote")
	}
	m := &pulseMic{client: client, conn: conn, fd: -1}
	ok := false
	defer func() {
		if !ok {
			m.close()
		}
	}()
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if err = client.Request(&proto.SetClientName{Props: proto.PropList{"application.name": proto.PropListString("AnyRemote Mic")}}, &proto.SetClientNameReply{}); err != nil {
		return nil, fmt.Errorf("连接音频服务失败：%w", err)
	}
	var info proto.GetServerInfoReply
	if err := client.Request(&proto.GetServerInfo{}, &info); err != nil {
		return nil, err
	}
	if strings.Contains(strings.ToLower(info.PackageName), "pipewire") {
		return openPipeWire(rate)
	}
	// Keep the argument passed to the audio server free of shell/module syntax.
	if !filepath.IsAbs(base) || strings.IndexFunc(base, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/_.-", r))
	}) >= 0 {
		base = "/tmp"
	}
	m.dir, err = os.MkdirTemp(base, "anyremote-mic-")
	if os.IsNotExist(err) {
		m.dir, err = os.MkdirTemp("/tmp", "anyremote-mic-")
	}
	if err != nil {
		return nil, err
	}
	m.fifo = filepath.Join(m.dir, "pcm")
	// The module creates the FIFO inside our 0700 directory. PulseAudio
	// refuses a pre-existing path while PipeWire accepts either.
	args := fmt.Sprintf("source_name=anyremote_mic file=%s format=s16le rate=%d channels=1 channel_map=mono source_properties='device.description=\"AnyRemote Mic\"'", m.fifo, rate)
	var reply proto.LoadModuleReply
	if err = client.Request(&proto.LoadModule{Name: "module-pipe-source", Args: args}, &reply); err != nil {
		return nil, fmt.Errorf("Linux 音频服务无法创建 AnyRemote Mic，请检查 module-pipe-source 是否可用：%w", err)
	}
	m.module, m.loaded = reply.ModuleIndex, true
	// Some servers acknowledge the module shortly before opening the FIFO.
	until := time.Now().Add(350 * time.Millisecond)
	for {
		m.fd, err = unix.Open(m.fifo, unix.O_WRONLY|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
		if (err != unix.ENXIO && err != unix.ENOENT) || time.Now().After(until) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		return nil, fmt.Errorf("无法连接 AnyRemote Mic：%w", err)
	}
	var stat unix.Stat_t
	if unix.Fstat(m.fd, &stat) != nil || stat.Mode&unix.S_IFMT != unix.S_IFIFO {
		return nil, errors.New("麦克风管道类型无效")
	}
	// Bound stale audio if the graph is suspended with no active readers.
	_, _ = unix.FcntlInt(uintptr(m.fd), unix.F_SETPIPE_SZ, max(4096, rate/5))
	ok = true
	return m, nil
}

func (*pulseMic) route() string { return "source" }
func (m *pulseMic) write(p []byte) error {
	for len(p) > 0 {
		n, err := unix.Write(m.fd, p)
		if err == unix.EINTR {
			continue
		}
		// The source may be idle. Do not block the remote control connection.
		if err == unix.EAGAIN {
			return nil
		}
		if err != nil || n <= 0 {
			return errors.New("Linux 上的 AnyRemote Mic 已断开，请在手机上重新点「说话」")
		}
		p = p[n:]
	}
	return nil
}
func (m *pulseMic) close() {
	if m.loaded {
		_ = m.conn.SetWriteDeadline(time.Now().Add(time.Second))
		_ = m.client.Request(&proto.UnloadModule{ModuleIndex: m.module}, nil)
	}
	if m.fd >= 0 {
		_ = unix.Close(m.fd)
		m.fd = -1
	}
	_ = m.conn.Close()
	if m.fifo != "" {
		_ = os.Remove(m.fifo)
	}
	if m.dir != "" {
		_ = os.Remove(m.dir)
	}
}
