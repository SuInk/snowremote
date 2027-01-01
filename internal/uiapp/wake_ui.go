package uiapp

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"anyremote/internal/protocol"
	"anyremote/internal/wakeup"
)

// MARK: - 远程唤醒
//
// A computer says how to wake it each time it is connected to; that is kept, and offered once it is
// offline: this computer sends Wake-on-LAN packets on its own network, and another computer that is
// on sends them on its own (internal/wakeup, as the phones do).

// wakeWait is how long a woken computer is waited for: a Mac takes seconds, a PC that was off longer.
const wakeWait = 2 * time.Minute

// rememberWake keeps how to wake a computer; an older one that says nothing keeps what it said before.
func (a *App) rememberWake(h protocol.HostInfo) {
	if h.HostID == "" || len(h.Wake) == 0 || reflect.DeepEqual(a.settings.WakeTargets[h.HostID], h.Wake) {
		return
	}
	if a.settings.WakeTargets == nil {
		a.settings.WakeTargets = map[string][]protocol.WakeTarget{}
	}
	a.settings.WakeTargets[h.HostID] = h.Wake
	a.saveSettings()
}

func (a *App) canWake(hostID string) bool { return len(a.settings.WakeTargets[hostID]) > 0 }

func (a *App) isWaking(hostID string) bool {
	since, ok := a.waking[hostID]
	return ok && time.Since(since) < wakeWait
}

func (a *App) wakeComputer(hostID, name string) {
	if a.isWaking(hostID) {
		return
	}
	if a.waking == nil {
		a.waking = map[string]time.Time{}
	}
	a.waking[hostID] = time.Now()
	req := wakeup.Request{
		HostID: hostID, Targets: a.settings.WakeTargets[hostID],
		Connected: a.conn, ConnectedHost: a.snapshot.Host, Store: a.authStore,
	}
	for _, sc := range a.sidebarComputers() {
		if sc.id != hostID {
			req.Relays = append(append(req.Relays, sc.ep), sc.eps...)
		}
	}
	go func() {
		_, err := wakeup.Wake(req)
		a.runUI(func() {
			if err != nil {
				delete(a.waking, hostID)
				a.pendingToast = fmt.Sprintf(tr("唤醒「%s」失败：%s"), name, tr(err.Error()))
			}
		})
	}()
}

// connectWoken connects to a computer that has come up after 唤醒, if its page is still the one shown.
func (a *App) connectWoken() {
	if len(a.waking) == 0 {
		return
	}
	for _, sc := range a.sidebarComputers() {
		if _, ok := a.waking[sc.id]; !ok {
			continue
		}
		waited := a.isWaking(sc.id)
		delete(a.waking, sc.id)
		if !waited || a.connecting || !strings.HasSuffix(a.deviceSel, ":"+sc.id) {
			continue
		}
		d := sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc}
		w := a.wakeWant
		a.wakeWant = wakeWish{}
		switch {
		case w.host != sc.id:
			a.connectAndStay(d)
		case w.desktop:
			a.enterDeviceDesktop(d, false)
		case w.window != 0:
			a.openDevicePage(d, navWindows)
			a.autoOpenWinID = w.window
		case w.page == navDevices:
			a.connectAndStay(d)
		default:
			a.openDevicePage(d, w.page)
			if w.term != nil {
				a.wantTerm = &wantedTerm{sc.id, *w.term}
			}
		}
		return
	}
}
