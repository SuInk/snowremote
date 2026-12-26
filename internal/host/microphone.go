package host

import (
	"errors"
	"sync"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// Only one authenticated client may feed the computer's shared microphone.
// A stalled sender loses its lease even if the control connection stays open.
type microphoneStream struct {
	mu     sync.Mutex
	owner  *clientConn
	id     string
	out    platform.MicrophoneOutput
	expiry *time.Timer
	last   time.Time
}

const microphoneIdle = 4 * time.Second

func (m *microphoneStream) closeLocked() {
	if m.owner == nil {
		return
	}
	m.expiry.Stop()
	m.out.CloseMicrophone()
	m.owner, m.out, m.id = nil, nil, ""
}

func (m *microphoneStream) inUse() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.owner != nil
}

func (m *microphoneStream) release(c *clientConn) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owner == c {
		m.closeLocked()
	}
}

func (m *microphoneStream) expire() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.owner != nil && time.Since(m.last) >= microphoneIdle {
		m.closeLocked()
	}
}

func (m *microphoneStream) packet(c *clientConn, p protocol.MicrophonePacket) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case <-c.closed:
		return errors.New("连接已关闭")
	default:
	}
	if p.Stream == "" || len(p.Stream) > 64 {
		return errors.New("麦克风会话无效")
	}
	if p.Action == "start" {
		if p.ID == "" || len(p.PCM) != 0 || p.Rate < 8000 || p.Rate > 96000 {
			return errors.New("录音参数无效")
		}
		if m.owner != nil {
			return errors.New("虚拟麦克风正在使用中")
		}
		out, ok := c.srv.plat.(platform.MicrophoneOutput)
		if !ok {
			return errors.New("电脑不支持虚拟麦克风")
		}
		if err := out.OpenMicrophone(p.Rate); err != nil {
			return err
		}
		m.owner, m.id, m.out = c, p.Stream, out
		m.last = time.Now()
		m.expiry = time.AfterFunc(microphoneIdle, m.expire)
		return nil
	}
	if m.owner != c || m.id != p.Stream {
		return errors.New("虚拟麦克风已断开，请重新开启")
	}
	if p.Action == "stop" {
		m.closeLocked()
		return nil
	}
	if p.Action != "pcm" || len(p.PCM) == 0 || len(p.PCM)%2 != 0 || len(p.PCM) > 32768 {
		m.closeLocked()
		return errors.New("音频帧无效")
	}
	if err := m.out.WriteMicrophone(p.PCM); err != nil {
		m.closeLocked()
		return err
	}
	m.last = time.Now()
	m.expiry.Reset(microphoneIdle)
	return nil
}

func (c *clientConn) microphone(p protocol.MicrophonePacket) {
	err := c.srv.mic.packet(c, p)
	if p.ID == "" {
		return
	}
	res := protocol.AgentVoiceResult{ID: p.ID, OK: err == nil}
	if err == nil && p.Action == "start" {
		m := &c.srv.mic
		m.mu.Lock()
		if r, ok := m.out.(interface{ MicrophoneRoute() string }); ok && m.owner == c && m.id == p.Stream {
			res.MicrophoneRoute = r.MicrophoneRoute()
		}
		m.mu.Unlock()
	}
	if err != nil {
		res.Error = err.Error()
	}
	out, _ := protocol.NewEnvelope(protocol.MsgAgentVoiceResult, "", res)
	_ = c.sendEnvelope(out)
}
