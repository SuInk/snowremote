package uiapp

import (
	"testing"
	"time"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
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
	if !a.updatePreviewLock(pc.ep, old, true, "tester") || !a.isDeviceLocked(d) {
		t.Fatal("fresh lock missing")
	}
	d.pc.id = "other"
	if a.isDeviceLocked(d) {
		t.Fatal("another device inherited lock")
	}
	d.pc = pc
	if a.updatePreviewLock(pc.ep, old, false, "") || !a.isDeviceLocked(d) {
		t.Fatal("late result replaced newer lock")
	}
	a.updatePreviewLock(pc.ep, a.remotePeekAt[pc.ep], false, "")
	if a.isDeviceLocked(d) || a.remotePeekAt[pc.ep].loginUser != "" {
		t.Fatal("failed or unlocked preview retained lock")
	}
	a.updatePreviewLock(pc.ep, a.remotePeekAt[pc.ep], true, "tester")
	pending := a.remotePeekAt[pc.ep]
	a.forgetLockPreview(sideComputer{id: pc.id, ep: "192.0.2.2:7890"})
	if a.updatePreviewLock(pc.ep, pending, true, "tester") || a.isDeviceLocked(d) {
		t.Fatal("old lock returned after connection on another route")
	}
}

func TestPreviewLockRouteChanges(t *testing.T) {
	a := newTestApp(t)
	old := discovery.DiscoveredHost{Host: protocol.HostInfo{HostID: "studio", HasGUI: true}, Endpoint: "192.0.2.1:7890", Source: "tailscale"}
	lan := old
	lan.Endpoint, lan.Source = "192.0.2.2:7890", "lan"
	for _, next := range [][]discovery.DiscoveredHost{nil, {old, lan}} {
		a.setDiscovered([]discovery.DiscoveredHost{old})
		p := remotePreview{host: old.Host.HostID, started: time.Now(), lockedAt: time.Now(), loginUser: "tester"}
		a.remotePeekAt = map[string]remotePreview{old.Endpoint: p}
		a.setDiscovered(a.discovered)
		if a.remotePeekAt[old.Endpoint] != p {
			t.Fatal("unchanged discovery dropped lock")
		}
		a.setDiscovered(next)
		a.setDiscovered([]discovery.DiscoveredHost{old})
		if _, ok := a.remotePeekAt[old.Endpoint]; ok || a.updatePreviewLock(old.Endpoint, p, true, "tester") {
			t.Fatal("previous lock survived route change")
		}
	}
}

func TestReselectComputerRefreshesLock(t *testing.T) {
	a := newTestApp(t)
	pc := sideComputer{id: "studio", ep: "192.0.2.1:7890"}
	d := sideDevice{kind: devPC, pc: pc, key: pcKey(pc)}
	a.deviceSel = d.key
	p := remotePreview{host: pc.id, started: time.Now(), lockedAt: time.Now()}
	a.remotePeekAt = map[string]remotePreview{pc.ep: p, "other": {host: "office"}}
	a.chooseDevice(d)
	if _, ok := a.remotePeekAt[pc.ep]; ok || a.isDeviceLocked(d) {
		t.Fatal("reselecting a computer kept its lock or refresh delay")
	}
	if a.updatePreviewLock(pc.ep, p, true, "tester") || a.remotePeekAt["other"].host != "office" {
		t.Fatal("late preview restored lock or selection cleared an unrelated device")
	}
}
