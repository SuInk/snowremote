package mobilecore

import (
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
	"crypto/rand"
	"errors"
	"sync"
	"time"
)

// Microphone belongs to exactly one computer connection. A reconnect must
// never move a live microphone to a different computer.
type Microphone struct {
	cli    *clientconn.Client
	stream string
	route  string
	mu     sync.Mutex
	closed bool
	err    error
	frames chan []byte
	done   chan struct{}
}

// StartMicrophone opens the computer's virtual input. Call off the UI thread.
func (c *Core) StartMicrophone(rate int) (*Microphone, error) {
	return c.startMicrophone("", rate)
}

// StartHostMicrophone pins a delayed permission result to the computer the user selected.
func (c *Core) StartHostMicrophone(hostID string, rate int) (*Microphone, error) {
	if hostID == "" {
		return nil, errors.New("未选择电脑")
	}
	return c.startMicrophone(hostID, rate)
}

func (c *Core) startMicrophone(hostID string, rate int) (*Microphone, error) {
	c.mu.Lock()
	cli, enabled, id := c.cli, c.state.Host.Microphone, c.state.Host.HostID
	c.mu.Unlock()
	if hostID != "" && hostID != id {
		return nil, errors.New("连接已切换，请重新开启麦克风")
	}
	if cli == nil || !enabled {
		return nil, errors.New("远端电脑当前版本不支持远程麦克风，请先更新电脑端 SnowRemote")
	}
	m := &Microphone{cli: cli, stream: rand.Text(), frames: make(chan []byte, 4), done: make(chan struct{})}
	route, err := cli.SendMicrophone(protocol.MicrophonePacket{Action: "start", Stream: m.stream, ID: rand.Text(), Rate: rate})
	if err != nil {
		return nil, err
	}
	switch route {
	case "pipe":
		m.route = "Windows 本机管道"
	case "cable":
		m.route = "CABLE Output"
	default:
		m.route = "AnyRemote Mic"
	}
	c.mu.Lock()
	if cli != c.cli {
		c.mu.Unlock()
		go m.pump()
		m.Close()
		return nil, errors.New("连接已切换")
	}
	c.mic = m
	c.mu.Unlock()
	go m.pump()
	return m, nil
}

// Destination is the active input selected by the host at startup.
func (m *Microphone) Destination() string { return m.route }

// Write accepts PCM16LE mono. Keep only recent audio during network stalls.
func (m *Microphone) Write(pcm []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return m.err
	}
	if m.closed {
		return errors.New("麦克风已关闭")
	}
	if len(pcm) == 0 || len(pcm)%2 != 0 || len(pcm) > 32768 {
		return errors.New("音频帧无效")
	}
	select {
	case m.frames <- append([]byte(nil), pcm...):
		return nil
	default:
	}
	select {
	case <-m.frames:
	default:
	}
	m.frames <- append([]byte(nil), pcm...)
	return nil
}

func (m *Microphone) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.closed {
		m.closed = true
		close(m.done)
	}
}

func (m *Microphone) pump() {
	defer m.cli.SendMicrophone(protocol.MicrophonePacket{Action: "stop", Stream: m.stream})
	var next time.Time
	for {
		select {
		case <-m.done:
			return
		case data := <-m.frames:
			select {
			case <-m.done:
				return
			default:
			}
			p := protocol.MicrophonePacket{Action: "pcm", PCM: data, Stream: m.stream}
			if time.Now().After(next) {
				p.ID = rand.Text()
				next = time.Now().Add(500 * time.Millisecond)
			}
			if _, err := m.cli.SendMicrophone(p); err != nil {
				m.mu.Lock()
				m.err = err
				m.mu.Unlock()
				return
			}
		}
	}
}
