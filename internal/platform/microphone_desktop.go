//go:build (linux && !android) || windows

package platform

import (
	"errors"
	"sync"
)

// A provider can be closed by host shutdown independently of the session lease.
type desktopMic struct {
	micMu  sync.Mutex
	output micSink
}

type micSink interface {
	write([]byte) error
	close()
	route() string
}

func (m *desktopMic) OpenMicrophone(rate int) error {
	m.micMu.Lock()
	defer m.micMu.Unlock()
	if m.output != nil {
		return errors.New("麦克风正在使用中")
	}
	if rate < 8000 || rate > 96000 {
		return errors.New("麦克风采样率无效")
	}
	s, err := openDesktopMic(rate)
	if err != nil {
		return err
	}
	m.output = s
	return nil
}

func (m *desktopMic) MicrophoneRoute() string {
	m.micMu.Lock()
	defer m.micMu.Unlock()
	if m.output == nil {
		return ""
	}
	return m.output.route()
}

func (m *desktopMic) WriteMicrophone(pcm []byte) error {
	m.micMu.Lock()
	defer m.micMu.Unlock()
	if m.output == nil {
		return errors.New("麦克风已关闭")
	}
	if len(pcm) == 0 || len(pcm)%2 != 0 || len(pcm) > 32768 {
		return errors.New("音频帧无效")
	}
	return m.output.write(pcm)
}

func (m *desktopMic) CloseMicrophone() {
	m.micMu.Lock()
	defer m.micMu.Unlock()
	if m.output != nil {
		m.output.close()
		m.output = nil
	}
}
