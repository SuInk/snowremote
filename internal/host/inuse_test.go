package host

import "testing"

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
		{"terminal", &clientConn{authed: true, termUnsub: map[string]func(){"t": func() {}}}, true},
		{"sound", &clientConn{authed: true, audioCancel: func() {}}, true},
		{"not let in", &clientConn{streams: map[uint32]*winStream{7: nil}}, false},
	} {
		s := &Server{clients: map[*clientConn]struct{}{tc.c: {}}}
		if got := s.InUse(); got != tc.want {
			t.Errorf("%s: InUse = %v, want %v", tc.name, got, tc.want)
		}
	}
}
