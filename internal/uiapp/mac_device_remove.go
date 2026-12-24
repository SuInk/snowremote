package uiapp

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// MARK: - Removing a device
//
// 移除设备 undoes what lets a device in: its pairing with this Mac, and its place on the AnyRemote
// account. It is on the row's right click and on the device's own page.

// deviceRemoval is what removing a row of 我的设备 takes away.
type deviceRemoval struct {
	name     string
	peers    []string // pairings with this Mac: every one the row stands for
	accounts []string // the same of its IDs on the account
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
	// A phone set up again has a new ID and one row (myPhones): the older ones go with it, or the row
	// would come right back.
	stands := func(otherID, otherName string) bool {
		return otherID == id || d.kind == devPhone && otherName != "" && sameDeviceName(otherName, d.name)
	}
	for _, ad := range a.accountDevices() {
		if !ad.IsSelf && (ad.DeviceID == id || !ad.isComputer() && stands(ad.DeviceID, ad.DeviceName)) {
			r.accounts = append(r.accounts, ad.DeviceID)
		}
	}
	if a.localHost != nil {
		for _, p := range a.localHost.TrustedPeers() {
			if stands(p.DeviceID, p.DeviceName) {
				r.peers = append(r.peers, p.DeviceID)
			}
		}
	}
	return r, len(r.accounts) > 0 || len(r.peers) > 0
}

func sameDeviceName(x, y string) bool {
	norm := func(n string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), ".local")) }
	return norm(x) == norm(y)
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
			a.localHost.RemoveTrustedPeer(id)
			a.localHost.DisconnectClient(id)
		}
	}
	a.deviceSel = "all" // its page is gone: the list shows it went
	if len(r.accounts) == 0 {
		return
	}
	for _, id := range r.accounts {
		if _, ok := a.settings.LastTerminals[id]; ok {
			delete(a.settings.LastTerminals, id)
			a.saveSettings()
		}
		if a.connectedTo(id) {
			a.disconnectRemote()
			a.page = navDevices
		}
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
		note = tr("它会退出你的账号，不能再连接你的电脑。在那台设备上重新登录就会再加入。")
	}
	if max(len(r.peers), len(r.accounts)) > 1 {
		note += tr("同名的其他设备记录会一起移除。")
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

// renderRemoveDeviceAction is the 移除设备 button on a phone's or an offline computer's page.
func (a *App) renderRemoveDeviceAction(c *ui.Context, d sideDevice) {
	if _, ok := a.removalOf(d); !ok {
		return
	}
	t := c.Theme()
	b := ui.ButtonBase(c.Key("dev-act-remove")).Height(34).Margin(22, 0, 0, 0).Padding(0, 16).Radius(999).Gap(7).
		Center().Shrink(0).Label(tr("移除设备")).FocusRing(false)
	bg := t.Danger.Alpha(0.10)
	if b.Hovered() {
		bg = t.Danger.Alpha(0.17)
	}
	b.Background(bg).Children(func() {
		sf(c, "trash", svgTrash, 13).Color(t.Danger)
		ui.Text(c, tr("移除设备")).FontSize(13).FontWeight(500).TextColor(t.Danger).SingleLine()
	})
	if b.Clicked() {
		a.askRemoveDevice(d)
	}
}
