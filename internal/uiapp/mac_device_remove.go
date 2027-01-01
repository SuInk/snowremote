package uiapp

import (
	"fmt"
	"slices"

	"anyremote/internal/terminalmcp"

	"github.com/egoist/mygo/ui"
)

// MARK: - Removing a device
//
// 移除设备 undoes what lets a device in: its pairing with this Mac, and its place in the device
// group. It is on the row's right click and on the device's own page.

// deviceRemoval is what removing a row of 我的设备 takes away.
type deviceRemoval struct {
	hostID   string
	name     string
	peers    []string // pairings with this Mac: every one the row stands for
	accounts []string // devices signed in to the account
	groups   []string // group memberships, independent of sign-in
}

// An outgoing computer can have local data even without an incoming pairing.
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
	if id == "" || id == a.authStore.Identity().DeviceID || (a.localHost != nil && id == a.localHost.HostID()) {
		return r, false
	}
	r.hostID = orderID(d)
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
	if a.onAccount(id) {
		r.accounts = append(r.accounts, id)
	}
	return r, r.hostID != "" || len(r.groups) > 0 || len(r.accounts) > 0 || len(r.peers) > 0
}

// askRemoveDevice opens the question for d.
func (a *App) askRemoveDevice(d sideDevice) {
	if r, ok := a.removalOf(d); ok {
		a.removeAsk, a.removeAskOpen = r, true
	}
}

// Delete the grant before forgetting the key, so reconnecting cannot revive it.
func (a *App) deleteComputer(id string) error {
	access, err := terminalmcp.LoadAccess(a.configDir)
	if err != nil {
		return err
	}
	if slices.Contains(access.Devices, id) {
		access.Devices = slices.DeleteFunc(access.Devices, func(v string) bool { return v == id })
		if err := terminalmcp.SaveAccess(a.configDir, access); err != nil {
			return err
		}
	}
	if a.mcpPrefs != nil {
		a.mcpPrefs.access = access
	}
	a.disconnectOther(id)
	if a.connectedTo(id) || (a.desiredHost == id && (a.connecting || a.reconnecting)) {
		a.disconnectRemote()
	}
	if err := a.authStore.ForgetHost(id); err != nil {
		return err
	}
	if a.localHost != nil {
		a.localHost.RemoveTrustedPeer(id)
		a.localHost.DisconnectClient(id)
	} else {
		a.authStore.RemoveTrustedPeer(id)
	}
	a.clearRecords(id)
	delete(a.settings.LastUsed, id)
	delete(a.settings.WakeTargets, id)
	delete(a.settings.GroupOf, id)
	delete(a.heardNames, id)
	a.settings.ComputerOrder = slices.DeleteFunc(a.settings.ComputerOrder, func(v string) bool { return v == id })
	a.saveSettings()
	return nil
}

func (a *App) removeDevice(r deviceRemoval) {
	if len(r.accounts) > 0 && (a.acctBusy || a.acct == nil) {
		a.errorBanner = tr("账号正忙，请稍后再移除")
		return
	}
	if len(r.groups) > 0 && a.group == nil {
		a.errorBanner = tr("设备组暂不可用，请稍后再试。")
		return
	}
	if r.hostID != "" {
		if err := a.deleteComputer(r.hostID); err != nil {
			a.errorBanner = tr("未能完整删除本机设备数据，请检查存储空间和文件权限后重试。")
			return
		}
		a.page = navDevices
	} else if a.localHost != nil {
		for _, id := range r.peers {
			a.disconnectOther(id)
			a.localHost.RemoveTrustedPeer(id)
			a.localHost.DisconnectClient(id)
			a.clearRecords(id)
		}
	}
	a.deviceSel = "all"
	for _, id := range r.groups {
		a.group.Remove(id)
	}
	if len(r.accounts) == 0 {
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
	note := tr("这台 Mac 将撤销对该设备的授权并断开当前连接。下次连接时需要重新授权。")
	title, action := fmt.Sprintf(tr("移除“%s”？"), r.name), tr("移除")
	if r.hostID != "" {
		title, action = fmt.Sprintf(tr("删除“%s”？"), r.name), tr("删除")
		note = tr("将断开连接，永久删除本机的配对、解锁凭据、MCP 授权、会话记录和未发送消息。在线电脑可能再次被发现。")
	}
	if len(r.accounts) > 0 {
		note += "\n" + tr("该设备会退出账号，影响其他电脑的访问。")
	}
	if len(r.groups) > 0 {
		note += "\n" + tr("该设备也会从设备组移除，其他成员将失去组内访问权限。")
	}
	macDialog(c, &a.removeAskOpen, title, note, func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if macButton(c.Key("rmdev-cancel"), tr("取消"), false).Clicked() {
				a.removeAskOpen = false
			}
			if dangerButton(c, "rmdev-go", action) {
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
