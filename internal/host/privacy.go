package host

import (
	"sync"
	"time"

	"anyremote/internal/platform"
)

// privacyState is who asked for the privacy curtain (隐私屏保): the computer's screens stay
// covered while any device watching a whole display wants them so.
type privacyState struct {
	mu    sync.Mutex
	want  map[*clientConn]bool
	shown bool
	off   *time.Timer // lifting it waits a moment: a stream started again straight after keeps it
}

// setPrivacy records whether c wants the computer's screens covered.
func (s *Server) setPrivacy(c *clientConn, on bool) {
	curtain, ok := s.plat.(platform.PrivacyCurtain)
	if !ok {
		return
	}
	p := &s.privacy
	p.mu.Lock()
	defer p.mu.Unlock()
	if on {
		if p.want == nil {
			p.want = map[*clientConn]bool{}
		}
		p.want[c] = true
	} else {
		delete(p.want, c)
	}
	if len(p.want) > 0 {
		if p.off != nil {
			p.off.Stop()
			p.off = nil
		}
		if !p.shown {
			p.shown = true
			curtain.SetPrivacyCurtain(true)
		}
		return
	}
	if p.shown && p.off == nil {
		p.off = time.AfterFunc(1500*time.Millisecond, func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.off = nil
			if len(p.want) == 0 && p.shown {
				p.shown = false
				curtain.SetPrivacyCurtain(false)
			}
		})
	}
}

// SetPrivacyLook sets what the curtain shows on this computer's screens.
func (s *Server) SetPrivacyLook(look platform.CurtainLook) {
	if curtain, ok := s.plat.(platform.PrivacyCurtain); ok {
		curtain.SetPrivacyLook(look)
	}
}
