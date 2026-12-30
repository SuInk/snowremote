package mobilecore

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"anyremote/internal/sshconn/sshtest"
)

type bufSink struct {
	mu     sync.Mutex
	out    strings.Builder
	closed bool
	states []string
}

func (s *bufSink) OnOutput(b []byte) { s.mu.Lock(); s.out.Write(b); s.mu.Unlock() }
func (s *bufSink) OnState(phase string, _ int, result string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.states = append(s.states, phase+result)
	s.closed = phase == "closed"
}
func (s *bufSink) text() string { s.mu.Lock(); defer s.mu.Unlock(); return s.out.String() }

func TestOpenSSHCodes(t *testing.T) {
	srv, err := sshtest.Start("pw", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	c, err := NewCore(t.TempDir(), "iPhone", nil)
	if err != nil {
		t.Fatal(err)
	}
	if k := c.SSHPublicKey(); !strings.HasPrefix(k, "ssh-ed25519 ") || !strings.HasSuffix(k, "snowremote@iPhone") {
		t.Fatalf("public key %q", k)
	}
	saved, err := c.SaveSSHHost(fmt.Sprintf(`{"name":"box","addr":%q,"port":%d,"user":"me","auth":"password"}`, srv.Addr, srv.Port))
	if err != nil {
		t.Fatal(err)
	}
	var h struct{ ID, Target string }
	_ = json.Unmarshal([]byte(saved), &h)
	if h.ID == "" || !strings.Contains(c.SSHHostsJSON(), h.ID) {
		t.Fatalf("saved %s, hosts %s", saved, c.SSHHostsJSON())
	}
	type result struct {
		OK                         bool
		Code, Fingerprint, Message string
	}
	open := func(pw, trust string, sink SSHSink) result {
		var r result
		_ = json.Unmarshal([]byte(c.OpenSSH(h.ID, pw, trust, false, 80, 24, sink)), &r)
		return r
	}
	if r := open("", "", nil); r.Code != "need-password" {
		t.Fatalf("no password: %+v", r)
	}
	r := open("pw", "", nil)
	if r.Code != "unknown-host" || !strings.HasPrefix(r.Fingerprint, "SHA256:") {
		t.Fatalf("first: %+v", r)
	}
	if r2 := open("bad", r.Fingerprint, nil); r2.Code != "auth" {
		t.Fatalf("bad password: %+v", r2)
	}
	sink := &bufSink{}
	if r3 := open("pw", "", sink); !r3.OK {
		t.Fatalf("open: %+v", r3)
	}
	c.SSHWrite([]byte("ls\n"))
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(sink.text(), "LS") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(sink.text(), "welcome") || !strings.Contains(sink.text(), "LS") {
		t.Fatalf("output %q", sink.text())
	}
	// Speech goes as one line, as a paste once what runs there asked for pastes.
	heard := func(want string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for !strings.Contains(sink.text(), want) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if !strings.Contains(sink.text(), want) {
			t.Fatalf("no %q in %q", want, sink.text())
		}
	}
	if err := c.SendSSHVoiceText(" \n "); err == nil {
		t.Fatal("sent nothing said")
	}
	if err := c.SendSSHVoiceText("fix\nthe bug"); err != nil {
		t.Fatal(err)
	}
	heard("FIX THE BUG\r")
	if strings.Contains(sink.text(), "\x1b[200~") {
		t.Fatal("pasted without being asked to")
	}
	c.noteSSHModes([]byte("x\x1b[?20")) // split between two reads
	c.noteSSHModes([]byte("04h"))
	if err := c.SendSSHVoiceText("again"); err != nil {
		t.Fatal(err)
	}
	heard("\x1b[200~AGAIN\x1b[201~\r")
	// A dropped connection comes back; what asked for pastes is gone with the old shell.
	srv.Drop()
	heard("已重新连接")
	c.WakeSSH()
	if err := c.SendSSHVoiceText("back"); err != nil {
		t.Fatal(err)
	}
	heard("BACK\r")
	sink.mu.Lock()
	states := strings.Join(sink.states, " ")
	sink.mu.Unlock()
	if states != "reconnecting open" {
		t.Fatalf("states %q", states)
	}
	c.CloseSSH()
	time.Sleep(100 * time.Millisecond)
	sink.mu.Lock()
	closed := sink.closed
	sink.mu.Unlock()
	if !closed {
		t.Fatal("sink not told the session closed")
	}
	if err := c.SendSSHVoiceText("anyone"); err == nil {
		t.Fatal("spoke to a closed session")
	}
	c.RemoveSSHHost(h.ID)
	if c.SSHHostsJSON() != "[]" {
		t.Fatalf("after remove %s", c.SSHHostsJSON())
	}
}

func TestParseSSHCommand(t *testing.T) {
	for text, want := range map[string]string{
		"ssh -i ~/k/aws.pem -p 2222 me@box": `{"ok":true,"addr":"box","port":2222,"user":"me","key_file":"aws.pem","message":""}`,
		"192.168.1.10":                      `{"ok":false,"addr":"","port":0,"user":"","key_file":"","message":""}`,
	} {
		if got := ParseSSHCommand(text); got != want {
			t.Errorf("%q: %s", text, got)
		}
	}
	if got := ParseSSHCommand("ssh -J hop me@box"); !strings.Contains(got, "跳板机") {
		t.Errorf("jump: %s", got)
	}
}
