package host

import (
	"strings"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// A Skydive request never falls back to generic window or terminal input.
func (s *Server) skydive(req protocol.AgentVoice) protocol.AgentVoiceResult {
	res := protocol.AgentVoiceResult{ID: req.ID}
	if req.SessionID != "" || req.WindowID != 0 || len(req.Audio) != 0 || req.Force || req.Submit {
		res.Error = "Skydive 指令不能指定其他输入目标"
		return res
	}
	text := strings.TrimSpace(req.Text)
	switch req.Skydive {
	case protocol.SkydiveOpen, protocol.SkydiveStop:
		if text != "" {
			res.Error = "打开或停止 Skydive 时不能发送文字"
			return res
		}
	case protocol.SkydiveSend:
		if text == "" || len(text) > 8192 || strings.ContainsRune(text, 0) {
			res.Error = "请发送非空指令，最多 8192 字节，不能含空字符"
			return res
		}
	default:
		res.Error = "未知的 Skydive 操作"
		return res
	}
	sky, ok := s.plat.(platform.SkydiveController)
	if !ok || !sky.HasSkydive() {
		res.Error = "这台电脑不支持 Skydive"
		return res
	}
	// Never queue a prompt behind a previous one. Stop must still reach a
	// task whose submission is waiting for the composer to acknowledge it.
	if req.Skydive == protocol.SkydiveStop {
		s.skydiveMu.Lock()
	} else if !s.skydiveMu.TryLock() {
		res.Error = "Skydive 正在处理上一次操作"
		return res
	}
	defer s.skydiveMu.Unlock()
	if l := s.plat.LockStatus(); l.ScreenLocked || l.Secure {
		res.Error = "电脑锁着，先解锁"
		return res
	}
	if err := sky.Skydive(req.Skydive, text); err != nil {
		res.Error = err.Error()
		return res
	}
	res.OK = true
	res.Submitted = req.Skydive == protocol.SkydiveSend
	return res
}
