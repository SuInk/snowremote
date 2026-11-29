//go:build darwin || linux

package ptymgr

import (
	"testing"

	"anyremote/internal/protocol"
)

// Two devices on one terminal: it takes the smaller screen, and the bigger one's when that leaves.
func TestTerminalFitsSmallestDevice(t *testing.T) {
	m := NewManager(nil)
	sess, err := m.Create(protocol.TermCreateRequest{Title: "t", Cols: 120, Rows: 50}, "/bin/sh")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Kill(sess.Info().SessionID)

	_, _, resizeA, unsubA := sess.Subscribe(100, 40)
	defer unsubA()
	_, _, _, unsubB := sess.Subscribe(60, 30)
	if i := sess.Info(); i.Cols != 60 || i.Rows != 30 {
		t.Fatalf("with both: %dx%d, want 60x30", i.Cols, i.Rows)
	}
	resizeA(50, 45)
	if i := sess.Info(); i.Cols != 50 || i.Rows != 30 {
		t.Fatalf("after A shrinks: %dx%d, want 50x30", i.Cols, i.Rows)
	}
	unsubB()
	if i := sess.Info(); i.Cols != 50 || i.Rows != 45 {
		t.Fatalf("after B leaves: %dx%d, want 50x45", i.Cols, i.Rows)
	}
}
