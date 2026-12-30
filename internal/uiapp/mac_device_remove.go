package uiapp

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// MARK: - Removing a device
//
// 移除设备 undoes what lets a device in: its pairing with this Mac, and its place in the device
// group. It is on the row's right click and on the device's own page.

// deviceRemoval is what removing a row of 我的设备 takes away.
type deviceRemoval struct {
	name     string
	peers    []string // pairings with this Mac: every one the row stands for
	accounts []string // account-only devices
	groups   []string // group memberships, independent of sign-in
}

// removalOf is what removing d would undo; ok is false when nothing keeps d in the list but being
// nearby, or it is this Mac.
func (a *App) removalOf(d sideDevice) (r deviceRemoval, ok bool) {
	id := ""
	switch d.kind {
	case devPhone:
		id = d.phone.id
	case devPC:
		id = d.pc.id
	case devOffline:
		id = d.offline.DeviceID
	default:
		return r, false
	}
	r.name = d.name
	for _, ad := range a.groupDevices() {
		if !ad.IsSelf && ad.DeviceID == id {
			r.groups = append(r.groups, ad.DeviceID)
		}
	}
	if a.localHost != nil {
		for _, p := range a.localHost.TrustedPeers() {
			if p.DeviceID == id {
				r.peers = append(r.peers, p.DeviceID)
			}
		}
	}
	// For a device in both lists, the device row manages the group.
	// The account page always manages sign-ins independently.
	if len(r.groups) == 0 && a.onAccount(id) {
		r.accounts = append(r.accounts, id)
	}
	return r, len(r.groups) > 0 || len(r.accounts) > 0 || len(r.peers) > 0
}

// askRemoveDevice opens the question for d.
func (a *App) askRemoveDevice(d sideDevice) {
	if r, ok := a.removalOf(d); ok {
		a.removeAsk, a.removeAskOpen = r, true
	}
}

// removeDevice takes the device out, and ends what it is doing here now.
func (a *App) removeDevice(r deviceRemoval) {
	if a.localHost != nil {
		for _, id := range r.peers {
			a.disconnectOther(id)
			a.localHost.RemoveTrustedPeer(id)
			a.localHost.DisconnectClient(id)
			a.clearRecords(id)
		}
	}
	a.deviceSel = "all" // its page is gone: the list shows it went
	for _, id := range r.groups {
		a.disconnectOther(id)
		if a.connectedTo(id) {
			a.disconnectRemote()
			a.page = navDevices
		}
		a.clearRecords(id)
	}
	for _, id := range r.groups {
		a.group.Command("remove", id)
	}
	if len(r.accounts) == 0 {
		return
	}
	for _, id := range r.accounts {
		if a.connectedTo(id) {
			a.disconnectRemote()
			a.page = navDevices
		}
		a.clearRecords(id)
	}
	if a.acctBusy { // accountCall would drop it without a word
		a.errorBanner = tr("账号正忙，请稍后再移除")
		return
	}
	a.accountCall(func() error {
		for _, id := range r.accounts {
			if err := a.acct.RemoveDevice(id); err != nil {
				return err
			}
		}
		return nil
	}, func(err error) {
		if err != nil {
			a.errorBanner = fmt.Sprintf(tr("没能把“%s”从账号移除：%s"), r.name, err.Error())
		}
		a.refreshAccount()
	})
}

// renderRemoveDeviceSheet asks before removing, in the app's own sheet.
func (a *App) renderRemoveDeviceSheet(c *ui.Context) {
	r := a.removeAsk
	note := tr("它和这台 Mac 的配对会作废，正在进行的控制会断开。以后要再连接，需要重新配对。")
	if len(r.accounts) > 0 {
		note = tr("移除后该设备会退出账号。请另行检查设备组和各台电脑上的授权。")
	} else if len(r.groups) > 0 {
		note = tr("移出设备组后会断开设备组连接。同一账号下的设备仍可通过账号连接。")
	}
	macDialog(c, &a.removeAskOpen, fmt.Sprintf(tr("移除“%s”？"), r.name), note, func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if macButton(c.Key("rmdev-cancel"), tr("取消"), false).Clicked() {
				a.removeAskOpen = false
			}
			if dangerButton(c, "rmdev-go", tr("移除")) {
				a.removeAskOpen = false
				a.removeDevice(r)
			}
		})
	})
}

// dangerButton is a sheet's red button.
func dangerButton(c *ui.Context, key, label string) bool {
	b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 14).Radius(8).Center().Label(label).FocusRing(false)
	bg := ui.Hex("#D0342C") // white text reads on it in both themes
	if b.Hovered() {
		bg = ui.Hex("#B82A23")
	}
	b.Background(bg).Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()
	})
	return b.Clicked()
}
