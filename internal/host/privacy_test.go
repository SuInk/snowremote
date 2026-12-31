package host

import (
	"encoding/json"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"anyremote/internal/protocol"
)

type localCurtain struct {
	typingMac
	starts, stops int
	exit          func()
	fail          error
}

func (l *localCurtain) PrivacyAvailable() bool { return true }
func (l *localCurtain) ShowPrivacyCurtain(exit func()) error {
	l.starts++
	l.exit = exit
	return l.fail
}
func (l *localCurtain) HidePrivacyCurtain() { l.stops++ }

func TestInteractivePrivacy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		screen := &localCurtain{}
		s := &Server{plat: screen}
		a := &clientConn{ctrlOut: make(chan []byte, 2)}
		b := &clientConn{ctrlOut: make(chan []byte, 2)}
		notice := func(c *clientConn) {
			t.Helper()
			synctest.Wait()
			select {
			case raw := <-c.ctrlOut:
				var env protocol.Envelope
				var e protocol.ErrorPayload
				if json.Unmarshal(raw, &env) != nil || env.Type != protocol.MsgError || json.Unmarshal(env.Payload, &e) != nil || e.Code != "privacy_failed" {
					t.Fatal("missing privacy warning")
				}
			default:
				t.Fatal("viewer not notified")
			}
		}
		s.setPrivacy(a, true, false)
		if screen.starts != 0 {
			t.Fatal("legacy default covered the screen")
		}
		s.setPrivacy(a, true, true)
		s.setPrivacy(b, true, true)
		exit := screen.exit
		exit()
		notice(a)
		notice(b)
		s.setPrivacy(a, false, false)
		s.setPrivacy(b, true, true)
		if screen.starts != 1 {
			t.Fatal("overrode local dismissal")
		}
		s.setPrivacy(b, false, false)
		s.setPrivacy(a, true, true)
		exit() // stale callback
		s.setPrivacy(b, true, true)
		s.setPrivacy(a, false, false)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if screen.starts != 2 || screen.stops != 0 {
			t.Fatal("lost remaining viewer")
		}
		s.setPrivacy(b, false, false)
		time.Sleep(time.Second)
		s.setPrivacy(a, true, true)
		time.Sleep(time.Second)
		synctest.Wait()
		if screen.stops != 0 {
			t.Fatal("screen flickered on stream restart")
		}
		a.srv = s
		a.streams = map[uint32]*winStream{42: {}}
		a.releaseUnusedCurtain()
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if screen.stops != 1 {
			t.Fatal("did not uncover after disconnect")
		}
		screen.fail = errors.New("test unavailable")
		s.setPrivacy(a, true, true)
		notice(a)
		if s.privacy.shown {
			t.Fatal("failed cover reported as active")
		}
	})
}

func TestInteractivePrivacyOnlyOnRequestedDisplays(t *testing.T) {
	for _, id := range []uint32{42, protocol.DisplayStreamFlag} {
		for _, on := range []bool{false, true} {
			req := protocol.StartWindowStreamRequest{WindowID: id}.WithPrivacy(on, true)
			if req.InteractivePrivacy != (id == protocol.DisplayStreamFlag && on) {
				t.Fatal(req)
			}
		}
	}
}
