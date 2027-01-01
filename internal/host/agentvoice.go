package host

import (
	"errors"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/ptymgr"
)

func (c *clientConn) createTerm(req protocol.TermCreateRequest, reqID string) {
	resolved := ""
	if req.PresetID != "" {
		resolved = c.srv.catalog.ResolveCLICommand(req.PresetID)
	}
	sess, err := c.srv.pty.Create(req, resolved)
	if err != nil {
		c.sendError(reqID, "term_create_failed", err.Error())
		return
	}
	snap, _ := protocol.NewEnvelope(protocol.MsgStateSnapshot, reqID, c.srv.Snapshot())
	_ = c.sendEnvelope(snap)
	c.attachTerm(sess.Info().SessionID, req.Cols, req.Rows)
}

// agentVoice passes something said on the phone to the agent in a terminal (对 agent 说话).
func (c *clientConn) agentVoice(req protocol.AgentVoice) {
	if req.Skydive != "" || req.WindowID != 0 {
		var res protocol.AgentVoiceResult
		if req.Skydive != "" {
			res = c.srv.skydive(req)
		} else {
			res = c.srv.windowVoice(req)
		}
		out, _ := protocol.NewEnvelope(protocol.MsgAgentVoiceResult, "", res)
		_ = c.sendEnvelope(out)
		return
	}
	res := protocol.AgentVoiceResult{ID: req.ID}
	err := errors.New("未找到该终端会话")
	if len(req.Audio) > protocol.MaxVoiceBytes {
		err = errors.New("录音时长超出限制，请分段录制")
	} else if sess, ok := c.srv.pty.Get(req.SessionID); ok {
		if len(req.Audio) > 0 {
			err = sess.SendVoice(req.Audio, "."+req.Format)
		} else {
			err = sess.SendPrompt(req.Text)
		}
	}
	res.OK = err == nil
	if err != nil {
		res.NeedText = errors.Is(err, ptymgr.ErrCantHear)
		res.Error = err.Error()
	}
	out, _ := protocol.NewEnvelope(protocol.MsgAgentVoiceResult, "", res)
	_ = c.sendEnvelope(out)
}

// windowVoice types what was said into the text box with the focus in a window. Without one the
// letters would be the app's shortcuts, so then nothing is typed.
func (s *Server) windowVoice(req protocol.AgentVoice) protocol.AgentVoiceResult {
	res := protocol.AgentVoiceResult{ID: req.ID}
	text := ptymgr.PromptText(req.Text)
	if text == "" {
		res.Error = "未检测到语音内容"
		return res
	}
	if l := s.plat.LockStatus(); l.ScreenLocked || l.Secure {
		res.Error = "电脑当前处于锁屏状态，请先解锁"
		return res
	}
	target := platform.TypingUnknown
	if ti, ok := s.plat.(platform.TypingInspector); ok {
		// An app asked for the first time takes a moment to say.
		for try := 0; ; try++ {
			target = ti.TypingTarget(req.WindowID)
			if target != platform.TypingNowhere || try == 3 {
				break
			}
			time.Sleep(150 * time.Millisecond)
		}
	}
	mode := s.windowVoiceMode(req.WindowID)
	switch {
	case target == platform.TypingPassword:
		res.Error = "当前焦点位于密码输入框，已跳过填入"
		return res
	case target == platform.TypingNowhere:
		res.Error = "当前焦点不在输入框内，请先点击目标输入框"
		return res
	case target == platform.TypingUnknown && !req.Force && mode == "":
		res.Unsure = true
		return res
	}
	ev := protocol.InputEvent{WindowID: req.WindowID, Kind: protocol.InputIMEText, Text: text}
	if req.Submit && (target == platform.TypingTextBox || (target == platform.TypingUnknown && (mode != "" || (req.Force && protocol.IsDisplayStream(req.WindowID))))) {
		waiting := false
		if ai, ok := s.plat.(platform.AIStatusInspector); ok {
			waiting = ai.AIStatus(req.WindowID) == protocol.AIApproval // Enter might answer its question
		}
		if !waiting {
			s.aiMu.Lock()
			waiting = s.aiStatus[req.WindowID] == protocol.AIApproval
			s.aiMu.Unlock()
		}
		if !waiting {
			ev.Submit = protocol.SubmitEnter
		}
	}
	if err := s.plat.InjectInput(ev); err != nil {
		res.Error = "文本输入失败：" + err.Error()
		return res
	}
	res.OK, res.Submitted = true, ev.Submit != protocol.SubmitNone
	return res
}

// windowVoiceMode returns the catalog WindowVoice policy for a GUI window, or "" for generic
// windows and whole-desktop streams.
func (s *Server) windowVoiceMode(windowID uint32) string {
	if s.catalog == nil || protocol.IsDisplayStream(windowID) {
		return ""
	}
	wins, err := s.plat.ListWindows()
	if err != nil || len(wins) == 0 {
		return ""
	}
	for _, app := range s.catalog.Snapshot(wins) {
		if app.WindowVoice == "" {
			continue
		}
		for _, w := range app.Windows {
			if w.WindowID == windowID {
				return app.WindowVoice
			}
		}
	}
	return ""
}
