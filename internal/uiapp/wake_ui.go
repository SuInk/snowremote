package uiapp

import (
	"fmt"
	"reflect"
	"time"

	"github.com/egoist/mygo/ui"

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
				a.pendingToast = fmt.Sprintf(tr("唤醒「%s」失败：%s"), name, err.Error())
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
		if waited && a.deviceSel == "off:"+sc.id && !a.connecting {
			a.deviceSel = pcKey(sc)
			a.wantStayOnDevice = true
			a.openComputer(sc, true)
			a.page = navDevices
		}
	}
}

// renderWakeAction is the 唤醒 button on an offline computer's page.
func (a *App) renderWakeAction(c *ui.Context, d sideDevice) {
	id := d.offline.DeviceID
	if !a.canWake(id) {
		return
	}
	waking := a.isWaking(id)
	label := tr("唤醒")
	if waking {
		label = tr("正在唤醒…")
	}
	ui.Box(c).Height(18)
	if deviceAction(c, "off-wake", "power", svgPower, label, waking) {
		a.wakeComputer(id, d.name)
	}
	if waking {
		ui.Box(c).Height(8)
		ui.Text(c, tr("已经发出唤醒信号。它上线后会自动连上，关机的电脑可能要等一两分钟。")).FontSize(12).TextColor(c.Theme().TextMuted).TextAlign(ui.Center)
	}
}
