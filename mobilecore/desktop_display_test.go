package mobilecore

import (
	"anyremote/internal/remotedesk"
	"testing"
)

type displaySession struct {
	remotedesk.Session
	w, h, calls int
	deny        bool
}

func (s *displaySession) Size() (int, int)   { return s.w, s.h }
func (s *displaySession) CanResize() bool    { return true }
func (s *displaySession) ResizeDenied() bool { return s.deny }
func (s *displaySession) Resize(w, h int) error {
	s.calls++
	if !s.deny {
		s.w, s.h = w, h
	}
	return nil
}
func TestDesktopDisplayModes(t *testing.T) {
	s := &displaySession{w: 2560, h: 1440}
	c := Core{desk: s, deskGen: 9, deskDisplay: &desktopDisplay{vnc: true}}
	if c.ResizeDesktop(8, 600, 1200) != "closed" || c.ResizeDesktop(9, 333, 1200) != "invalid" || c.ResizeDesktop(9, 0, 0) != "ok" || s.calls != 0 {
		t.Fatal("unexpected request")
	}
	for _, size := range [][2]int{{600, 1200}, {1200, 600}, {1440, 900}, {0, 0}} {
		if got := c.ResizeDesktop(9, size[0], size[1]); got != "ok" {
			t.Fatal(got)
		}
	}
	if s.w != 2560 || s.h != 1440 || s.calls != 4 {
		t.Fatal("VNC did not restore the original size")
	}
	s.deny = true
	if c.ResizeDesktop(9, 800, 1280) != "denied" || s.w != 2560 {
		t.Fatal("VNC denial")
	}
	s.deny = false
	c.ResizeDesktop(9, 1440, 900)
	s.w, s.h = 1600, 1000
	c.ResizeDesktop(9, 0, 0)
	if s.w != 1600 || s.h != 1000 {
		t.Fatal("overwrote another viewer")
	}
	c.deskDisplay.vnc = false
	c.ResizeDesktop(9, 600, 1200)
	c.ResizeDesktop(9, 0, 0)
	if s.w != 600 || s.h != 1200 {
		t.Fatal("RDP host mode must keep negotiated size")
	}
}
