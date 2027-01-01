package mobilecore

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"anyremote/internal/rdpconn"
	"anyremote/internal/vncconn/vnctest"
)

type deskSink struct {
	frames chan []byte
	closed chan string
}

func (s *deskSink) OnDesktopFrame(w, h int, seq int64, b []byte) {
	select {
	case s.frames <- b:
	default:
	}
}
func (s *deskSink) OnDesktopClosed(msg string) { s.closed <- msg }

func TestOpenDesktopVNC(t *testing.T) {
	srv, err := vnctest.Start("pw", 40, 20, [3]byte{200, 10, 10})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	c, err := NewCore(t.TempDir(), "iPhone", nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := c.SaveSSHHost(fmt.Sprintf(`{"name":"pi","addr":%q,"port":%d,"kind":"vnc"}`, srv.Addr, srv.Port))
	if err != nil {
		t.Fatal(err)
	}
	var h struct{ ID, Kind, Auth string }
	_ = json.Unmarshal([]byte(saved), &h)
	if h.Kind != "vnc" || h.Auth != "password" {
		t.Fatalf("saved %s", saved)
	}
	type result struct {
		OK            bool
		Code          string
		Width, Height int
		SessionID     int64
	}
	open := func(pw string, remember bool, sink DesktopSink) result {
		var r result
		_ = json.Unmarshal([]byte(c.OpenDesktop(h.ID, pw, remember, sink)), &r)
		return r
	}
	if r := open("", false, nil); r.Code != "need-password" {
		t.Fatalf("no password: %+v", r)
	}
	if r := open("bad", false, nil); r.Code != "auth" {
		t.Fatalf("bad password: %+v", r)
	}
	sink := &deskSink{frames: make(chan []byte, 1), closed: make(chan string, 1)}
	r := open("pw", true, sink)
	if !r.OK || r.SessionID == 0 || r.Width != 40 || r.Height != 20 {
		t.Fatalf("open: %+v", r)
	}
	select {
	case b := <-sink.frames:
		img, err := jpeg.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if r, g, _, _ := img.At(20, 10).RGBA(); r>>8 < 180 || g>>8 > 40 {
			t.Fatalf("pixel %v", img.At(20, 10))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no picture")
	}

	c.DesktopInput(`{"kind":"mouse_down","rx":0.5,"ry":0.5}`)
	c.DesktopInput(`{"kind":"mouse_up","rx":0.5,"ry":0.5}`)
	c.DesktopInput(`{"kind":"mouse_scroll","delta_y":-1}`)
	c.DesktopInput(`{"kind":"key_shortcut","key":"c","modifiers":["ctrl"]}`)
	c.DesktopInput(`{"kind":"ime_text","text":"hé中","submit":"enter"}`)
	wantP := [][3]int{{20, 10, 1}, {20, 10, 0}, {20, 10, 8}, {20, 10, 0}}
	wantK := []uint32{0xffe3, 'c', 'h', 0xe9, 0x01000000 | '中', 0xff0d}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(srv.Keys()) < len(wantK) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := srv.Pointers(); !reflect.DeepEqual(got, wantP) {
		t.Errorf("pointers %v, want %v", got, wantP)
	}
	if got := srv.Keys(); !reflect.DeepEqual(got, wantK) {
		t.Errorf("keys %x, want %x", got, wantK)
	}

	if c.DesktopEnterPassword(r.SessionID-1, "demo", true) || c.DesktopEnterPassword(r.SessionID, "a\nb", false) {
		t.Fatal("accepted stale or multiline password")
	}
	if !c.DesktopEnterPassword(r.SessionID, "X!", false) {
		t.Fatal("manual password send failed")
	}
	wantK = append(wantK, 'X', '!')

	// Simulate Android's in-memory credential on the local test server.
	c.deskMu.Lock()
	gen := r.SessionID
	c.deskPassword = "aa中!"
	c.deskMu.Unlock()
	if c.DesktopTypePassword(gen-1, true) {
		t.Fatal("accepted password request for a stale desktop")
	}
	if !c.DesktopTypePassword(gen, false) || !c.DesktopTypePassword(gen, true) {
		t.Fatal("password send failed")
	}
	for range 2 {
		wantK = append(wantK, 'a', 'a', 0x01000000|'中', '!')
	}
	wantK = append(wantK, 0xff0d)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(srv.Keys()) < len(wantK) {
		time.Sleep(20 * time.Millisecond)
	}
	if !reflect.DeepEqual(srv.Keys(), wantK) {
		t.Error("unexpected password key sequence")
	}

	// Remembered: opens without the password.
	c.CloseDesktop()
	if msg := <-sink.closed; msg != "" {
		t.Errorf("closed by CloseDesktop: %q", msg)
	}
	r = open("", false, nil)
	if !r.OK {
		t.Fatalf("remembered: %+v", r)
	}
	if runtime.GOOS != "android" && c.DesktopTypePassword(r.SessionID, true) {
		t.Fatal("remembered VNC password available for typing after login")
	}
	c.CloseDesktop()
	if !strings.Contains(c.SSHHostsJSON(), `"kind":"vnc"`) {
		t.Errorf("hosts %s", c.SSHHostsJSON())
	}
}

func TestOpenDesktopRDP(t *testing.T) {
	srv, err := rdpconn.StartTestServer("alice", "pw", 64, 48)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	c, err := NewCore(t.TempDir(), "iPhone", nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := c.SaveSSHHost(fmt.Sprintf(`{"addr":%q,"port":%d,"user":"alice","kind":"rdp"}`, srv.Addr, srv.Port))
	if err != nil {
		t.Fatal(err)
	}
	var h struct{ ID string }
	_ = json.Unmarshal([]byte(saved), &h)
	type result struct {
		OK            bool
		Code          string
		Width, Height int
		SessionID     int64
	}
	open := func(pw string, sink DesktopSink) result {
		var r result
		_ = json.Unmarshal([]byte(c.OpenDesktop(h.ID, pw, false, sink)), &r)
		return r
	}
	if r := open("", nil); r.Code != "need-password" {
		t.Fatalf("no password: %+v", r)
	}
	if r := open("bad", nil); r.Code != "auth" {
		t.Fatalf("bad password: %+v", r)
	}
	sink := &deskSink{frames: make(chan []byte, 1), closed: make(chan string, 1)}
	r := open("pw", sink)
	if !r.OK || r.Width != 64 || r.Height != 48 {
		t.Fatalf("open: %+v", r)
	}
	if runtime.GOOS != "android" && c.DesktopTypePassword(r.SessionID, false) {
		t.Fatal("RDP password available for typing after login")
	}
	select {
	case b := <-sink.frames:
		if _, err := jpeg.Decode(bytes.NewReader(b)); err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no picture")
	}
	c.DesktopInput(`{"kind":"mouse_down","rx":0.5,"ry":0.5}`)
	c.DesktopInput(`{"kind":"ime_text","text":"a"}`)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && len(srv.Events()) < 3 {
		time.Sleep(20 * time.Millisecond)
	}
	want := [][]byte{{0x20, 0x00, 0x90, 32, 0, 24, 0}, {0x80, 'a', 0}, {0x81, 'a', 0}}
	if got := srv.Events(); !reflect.DeepEqual(got, want) {
		t.Errorf("events %x, want %x", got, want)
	}
	c.CloseDesktop()
}
