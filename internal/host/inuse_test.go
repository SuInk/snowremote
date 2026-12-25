package host

import (
	"runtime"
	"testing"
	"time"

	"anyremote/internal/protocol"
	"anyremote/internal/ptymgr"
)

// A device that is only connected doesn't hold back an update; one that watches, listens or has a
// terminal open does.
func TestInUse(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    *clientConn
		want bool
	}{
		{"only connected", &clientConn{authed: true}, false},
		{"watching", &clientConn{authed: true, streams: map[uint32]*winStream{7: nil}}, true},
		{"sound", &clientConn{authed: true, audioCancel: func() {}}, true},
		{"not let in", &clientConn{streams: map[uint32]*winStream{7: nil}}, false},
	} {
		s := &Server{clients: map[*clientConn]struct{}{tc.c: {}}}
		if got := s.InUse(); got != tc.want {
			t.Errorf("%s: InUse = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// An open terminal counts only until it ends: a device may leave the ended one on its screen for hours.
func TestInUseTerminal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("runs cat")
	}
	pty := ptymgr.NewManager(nil)
	defer pty.CloseAll()
	sess, err := pty.Create(protocol.TermCreateRequest{Cwd: t.TempDir()}, "/bin/cat")
	if err != nil {
		t.Fatal(err)
	}
	c := &clientConn{authed: true, termUnsub: map[string]func(){sess.Info().SessionID: func() {}}}
	s := &Server{clients: map[*clientConn]struct{}{c: {}}, pty: pty}
	if !s.InUse() {
		t.Error("an open terminal doesn't count")
	}
	if err := sess.WriteInput([]byte{4}); err != nil { // Ctrl-D: cat ends by itself
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); sess.Running(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("cat didn't end")
		}
	}
	if s.InUse() {
		t.Error("a terminal that ended still counts")
	}
}
