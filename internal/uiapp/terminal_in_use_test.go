package uiapp

import (
	"testing"

	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// Another computer's terminal open here holds back an update until it ends.
func TestTerminalInUse(t *testing.T) {
	a := &App{}
	if a.terminalInUse() {
		t.Error("none open, but in use")
	}
	a.termConn, a.activeTermID = &clientconn.RemoteTermConn{}, "pty-1"
	if !a.terminalInUse() {
		t.Error("not in use while the connection is away")
	}
	a.conn = &clientconn.Client{}
	for _, tc := range []struct {
		name string
		list []protocol.TermSessionInfo
		want bool
	}{
		{"running", []protocol.TermSessionInfo{{SessionID: "pty-1", Running: true}}, true},
		{"ended", []protocol.TermSessionInfo{{SessionID: "pty-1"}, {SessionID: "pty-2", Running: true}}, false},
		{"closed", nil, false},
	} {
		a.snapshot.Sessions = tc.list
		if got := a.terminalInUse(); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestServerSessionsHoldBackAnUpdateRestart(t *testing.T) {
	a := &App{
		sshTerms: map[string]*sshTerm{"shell": {phase: "closed"}},
		desks:    map[string]*remoteDesk{"desktop": {phase: "failed"}},
	}
	a.fwds = map[int]*macForward{3000: {}}
	if a.serverSessionInUse() {
		t.Fatal("ended sessions and idle listeners should not block updates")
	}
	for _, phase := range []string{"connecting", "open"} {
		a.sshTerms["shell"].phase = phase
		if !a.serverSessionInUse() {
			t.Fatal("did not wait for SSH", phase)
		}
		a.sshTerms["shell"].phase = "closed"
		a.desks["desktop"].phase = phase
		if !a.serverSessionInUse() {
			t.Fatal("did not wait for VNC or RDP", phase)
		}
		a.desks["desktop"].phase = "closed"
	}
	a.fwds[3000].conns = 1
	if !a.serverSessionInUse() {
		t.Fatal("did not wait for a forwarded connection")
	}
}
