package host

import (
	"sync"
	"time"

	"anyremote/internal/platform"
)

// privacyState is who asked for the privacy curtain (隐私屏保): the computer's screens stay
// covered while any device watching a whole display wants them so.
type privacyState struct {
	mu         sync.Mutex
	want       map[*clientConn]bool
	shown      bool
	dismissed  bool
	generation uint64
	off        *time.Timer // lifting it waits a moment: a stream started again straight after keeps it
}

// setPrivacy records whether c wants the computer's screens covered.
func (s *Server) setPrivacy(c *clientConn, on, optedIn bool) {
	curtain, ok := s.plat.(platform.PrivacyCurtain)
	local, interactive := s.plat.(platform.InteractiveCurtain)
	if interactive {
		on = on && optedIn
	} else if !ok {
		return
	}
	p := &s.privacy
	p.mu.Lock()
	defer p.mu.Unlock()
	if on {
		if p.want == nil {
			p.want = map[*clientConn]bool{}
		}
		already := p.want[c]
		p.want[c] = true
		if p.dismissed {
			if !already {
				go c.sendError("", "privacy_failed", "电脑端已关闭隐私屏，当前桌面可见。")
			}
			return
		}
	} else {
		delete(p.want, c)
	}
	if len(p.want) > 0 {
		if p.dismissed {
			return
		}
		if p.off != nil {
			p.off.Stop()
			p.off = nil
		}
		if !p.shown {
			if interactive {
				p.generation++
				gen := p.generation
				if err := local.ShowPrivacyCurtain(func() { s.curtainExited(gen) }); err != nil {
					p.dismissed = true
					go c.sendError("", "privacy_failed", "无法开启隐私屏，当前桌面可见。"+err.Error())
					return
				}
			} else {
				curtain.SetPrivacyCurtain(true)
			}
			p.shown = true
		}
		return
	}
	p.dismissed = false
	if p.shown && p.off == nil {
		p.off = time.AfterFunc(1500*time.Millisecond, func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.off = nil
			if len(p.want) == 0 && p.shown {
				p.shown = false
				if interactive {
					local.HidePrivacyCurtain()
				} else {
					curtain.SetPrivacyCurtain(false)
				}
			}
		})
	}
}

// A local dismissal wins over subsequent bitrate or display updates. Only a
// fresh request after all viewers have turned privacy off may cover the screens again.
func (s *Server) curtainExited(gen uint64) {
	p := &s.privacy
	p.mu.Lock()
	if gen != p.generation || !p.shown {
		p.mu.Unlock()
		return
	}
	p.shown = false
	p.dismissed = len(p.want) != 0
	viewers := make([]*clientConn, 0, len(p.want))
	for c := range p.want {
		viewers = append(viewers, c)
	}
	p.mu.Unlock()
	for _, c := range viewers {
		c.sendError("", "privacy_failed", "电脑端已关闭隐私屏，当前桌面可见。")
	}
}

// SetPrivacyLook sets what the curtain shows on this computer's screens.
func (s *Server) SetPrivacyLook(look platform.CurtainLook) {
	if curtain, ok := s.plat.(platform.PrivacyCurtain); ok {
		curtain.SetPrivacyLook(look)
	}
}
