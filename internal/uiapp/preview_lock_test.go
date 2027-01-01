package uiapp

import (
	"testing"
	"time"
)

func TestPreviewLockFreshness(t *testing.T) {
	a := newTestApp(t)
	pc := sideComputer{id: "studio", ep: "192.0.2.1:7890"}
	d := sideDevice{kind: devPC, pc: pc}
	old := remotePreview{host: pc.id, started: time.Now(), lockedAt: time.Now().Add(-time.Minute)}
	a.remotePeekAt = map[string]remotePreview{pc.ep: old}
	if a.isDeviceLocked(d) {
		t.Fatal("expired preview still offers unlock")
	}
	if !a.updatePreviewLock(pc.ep, old, true) || !a.isDeviceLocked(d) {
		t.Fatal("fresh lock missing")
	}
	d.pc.id = "other"
	if a.isDeviceLocked(d) {
		t.Fatal("another device inherited lock")
	}
	d.pc = pc
	if a.updatePreviewLock(pc.ep, old, false) || !a.isDeviceLocked(d) {
		t.Fatal("late result replaced newer lock")
	}
	a.updatePreviewLock(pc.ep, a.remotePeekAt[pc.ep], false)
	if a.isDeviceLocked(d) {
		t.Fatal("failed or unlocked preview retained lock")
	}
	a.updatePreviewLock(pc.ep, a.remotePeekAt[pc.ep], true)
	pending := a.remotePeekAt[pc.ep]
	a.forgetLockPreview(sideComputer{id: pc.id, ep: "192.0.2.2:7890"})
	if a.updatePreviewLock(pc.ep, pending, true) || a.isDeviceLocked(d) {
		t.Fatal("old lock returned after connection on another route")
	}
}
