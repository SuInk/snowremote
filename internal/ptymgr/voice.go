package ptymgr

import (
	"errors"
	"strings"
	"time"
	"unicode"

	"anyremote/internal/protocol"
)

// Speaking to the agent in a terminal (对 agent 说话).

// voiceMode is how the session's agent takes speech: as the recording, as text, or not at
// all: in a shell a sentence would run as a command, even one an agent was running in a moment ago.
func voiceMode(codex *codexServer, agent bool) string {
	switch {
	case codex != nil:
		return protocol.VoiceAudio
	case agent:
		return protocol.VoiceText
	}
	return ""
}

// SendVoice hands the agent a recording. ErrCantHear means it wants text.
func (s *Session) SendVoice(data []byte, ext string) error {
	s.mu.Lock()
	codex, running := s.codex, s.info.Running
	s.mu.Unlock()
	if !running {
		return errors.New("该终端会话已结束")
	}
	if codex == nil {
		return ErrCantHear
	}
	if ext != ".wav" {
		ext = ".m4a"
	}
	return codex.sendVoice(data, ext)
}

// SendPrompt types what was said into the agent and sends it.
func (s *Session) SendPrompt(text string) error {
	text = PromptText(text)
	if text == "" {
		return errors.New("未检测到语音内容")
	}
	info := s.Info()
	if !info.Running {
		return errors.New("该终端会话已结束")
	}
	if info.Voice == "" {
		return errors.New("该终端当前没有运行中的 AI 会话")
	}
	if info.AIStatus == protocol.AIApproval {
		// The Enter would answer its question.
		return errors.New("当前 AI 正在等待确认操作，请先处理确认提示")
	}
	// Wrap in bracketed paste only when the TUI asked for DECSET 2004 (\x1b[?2004h); plain REPLs
	// and shells without it would receive literal "^[[200~" escape characters around the prompt.
	s.mu.Lock()
	paste := s.screen.bracketedPaste
	s.mu.Unlock()
	if paste {
		if err := s.WriteInput([]byte("\x1b[200~" + text + "\x1b[201~")); err != nil {
			return err
		}
		time.Sleep(200 * time.Millisecond)
		return s.WriteInput([]byte("\r"))
	}
	if err := s.WriteInput([]byte(text)); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	return s.WriteInput([]byte("\r"))
}

// PromptText is text on one line without control characters, which a terminal would act on.
func PromptText(text string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)), " ")
}
