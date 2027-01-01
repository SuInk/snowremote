package platform

import "testing"

func TestWindowsRestoreOwnership(t *testing.T) {
	old, next := &winStreamCtrl{}, &winStreamCtrl{}
	f := &phoneFit{owner: old}
	f.end(old, false)
	f.mu.Lock()
	if f.goHome == nil {
		f.mu.Unlock()
		t.Fatal("no reconnect grace")
	}
	f.owner = next
	f.mu.Unlock()
	f.end(old, true)
	if f.owner != next {
		t.Fatal("old stream cleared the new viewer")
	}
	f.end(next, true)
	if f.owner != nil || f.goHome != nil {
		t.Fatal("explicit stop left a pending restore")
	}
}
