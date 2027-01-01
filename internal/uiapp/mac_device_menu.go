package uiapp

import (
	"net/url"
	"slices"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
)

// MARK: - A device's right click, in the sidebar and in 全部设备

// enterDeviceDesktop shows a computer's desktop, connecting to it first when it isn't.
func (a *App) enterDeviceDesktop(d sideDevice, viewOnly bool) {
	a.deviceSel = d.key
	if a.sideConnected(d.pc) && a.conn != nil {
		a.openChosenDesktop(viewOnly)
		return
	}
	if a.settings.ViewOnly != viewOnly {
		a.settings.ViewOnly = viewOnly
		a.saveSettings()
	}
	a.wantDesktop = true
	a.wantStayOnDevice = true
	a.openComputer(d.pc, true)
	a.page = navDevices
}

// openDevicePage shows one of a computer's pages (终端, 会话…), connecting to it first when it isn't.
func (a *App) openDevicePage(d sideDevice, pg navPage) {
	a.deviceSel = d.key
	if a.sideConnected(d.pc) && a.conn != nil {
		a.leaveStreamIfOpen()
		a.page = pg
		return
	}
	a.openComputer(d.pc, true)
	a.page = pg
	a.wantDesktop = false
}

// buildDeviceMenu is a device row's right click.
func (a *App) buildDeviceMenu(c *ui.Context, m *ui.Menu, d sideDevice) {
	switch d.kind {
	case devPC:
		a.computerMenu(c, m, d)
	case devOffline:
		if a.canWake(d.offline.DeviceID) && m.Item(tr("唤醒")).Chosen() {
			a.wakeAndOpen(d, navDevices)
		}
		if m.Item(tr("会话")).Chosen() {
			a.openTab(d, navChat)
		}
		a.detailsMenuItem(m, d)
		m.Separator()
		a.copyMenuItems(c, m, d.name, nil)
		a.clearRecordsItem(m, d)
		m.Separator()
		if id := d.offline.DeviceID; id != "" && m.Item(tr("从列表移除")).Chosen() {
			if a.settings.HiddenOfflineHosts == nil {
				a.settings.HiddenOfflineHosts = make(map[string]bool)
			}
			a.settings.HiddenOfflineHosts[id] = true
			a.saveSettings()
			if a.deviceSel == d.key {
				a.deviceSel, a.page = "all", navDevices
			}
			c.Toast(tr("已从列表移除，配对和授权不变。"))
		}
	case devPhone:
		if m.Item(tr("会话")).Chosen() {
			a.chooseDevice(d)
		}
		if to := a.phoneChat(d.phone); !a.chatAway(to) && m.Item(tr("发送文件")).Chosen() {
			a.pickAndSendFiles(to)
		}
		if a.localHost != nil && m.Item(tr("共享与权限")).Chosen() {
			a.page, a.prefsSub = navPreferences, "host"
		}
		m.Separator()
		a.copyMenuItems(c, m, d.name, phoneAddrs(d.phone))
		a.clearRecordsItem(m, d)
		if a.phoneControlling(d.phone) {
			m.Separator()
			if m.Item(tr("断开连接")).Danger().Chosen() {
				a.localHost.DisconnectClient(d.phone.id)
			}
		}
	case devSelf:
		if m.Item(tr("共享与权限")).Chosen() {
			a.page, a.prefsSub = navPreferences, "host"
		}
		m.Separator()
		a.copyMenuItems(c, m, d.name, tailnet.Current().IPs)
	}
	a.groupMenu(m, orderID(d))
	if _, ok := a.removalOf(d); ok {
		m.Separator()
		if m.Item(tr("移除设备…")).Danger().Chosen() {
			a.askRemoveDevice(d)
		}
	}
}

// computerMenu is what an online computer can be asked for; connected to it, there is more.
func (a *App) computerMenu(c *ui.Context, m *ui.Menu, d sideDevice) {
	connected := a.sideConnected(d.pc) && a.conn != nil
	connecting := a.connecting && a.desiredEndpoint == d.pc.ep
	if !connected && !connecting && m.Item(a.connectLabel(d.pc)).Chosen() {
		a.wantStayOnDevice = true
		a.openComputer(d.pc, true)
		a.page = navDevices
	}
	if !connecting {
		if !connected && !d.pc.server && a.conn != nil && len(a.snapshot.Displays) > 0 && (a.split == nil || !a.split.sideConnected(d.pc)) {
			if m.Item(tr("与当前电脑分屏")).Chosen() {
				a.startSplit(d.pc)
			}
		}
		if !d.pc.server && (!connected || len(a.snapshot.Displays) > 0) {
			if m.Item(tr("进入桌面")).Chosen() {
				a.enterDeviceDesktop(d, false)
			}
			if m.Item(tr("仅观看")).Chosen() {
				a.enterDeviceDesktop(d, true)
			}
		}
		if m.Item(tr("打开终端")).Chosen() {
			a.openDevicePage(d, navTerminals)
		}
		m.Separator()
		if connected {
			if m.Item(tr("发送文件")).Chosen() {
				a.pickAndSendFiles(a.computerChat())
			}
			if m.Item(tr("发送剪贴板")).Chosen() {
				if a.hasSvc && a.services.ReadClipboard() == "" {
					c.Toast(tr("本机剪贴板是空的"))
				} else {
					a.PushClipboardToRemote()
					c.Toast(tr("已把本机剪贴板发到电脑"))
				}
			}
		}
		if m.Item(tr("会话")).Chosen() {
			a.openDevicePage(d, navChat)
		}
		if m.Item(tr("浏览电脑文件")).Chosen() {
			a.openDevicePage(d, navFiles)
		}
		if m.Item(tr("端口转发")).Chosen() {
			a.openDevicePage(d, navPorts)
		}
		m.Separator()
	}
	if connected && a.hasPowerMenu() {
		m.Submenu(tr("电源"), func(m *ui.Menu) { a.buildPowerMenu(c, m) })
	}
	a.copyMenuItems(c, m, d.name, endpointHosts(append([]string{d.pc.ep}, d.pc.eps...)))
	a.clearRecordsItem(m, d)
	if a.otherConnected(d.pc) {
		m.Separator()
		if m.Item(tr("断开连接")).Danger().Chosen() {
			a.disconnectOther(d.pc.id)
		}
	} else if connected || connecting {
		m.Separator()
		if m.Item(tr("断开连接")).Danger().Chosen() {
			a.wantDesktop = false
			a.disconnectRemote()
			a.deviceSel = d.key
			a.page = navDevices
		}
	}
}

func (a *App) detailsMenuItem(m *ui.Menu, d sideDevice) {
	if m.Item(tr("设备详情")).Chosen() {
		a.chooseDevice(d)
	}
}

// copyMenuItems copies a device's name, and its address: from a submenu when it has several.
func (a *App) copyMenuItems(c *ui.Context, m *ui.Menu, name string, addrs []string) {
	put := func(s string) {
		if a.hasSvc {
			a.services.WriteClipboard(s)
			c.Toast(tr("已复制"))
		}
	}
	if m.Item(tr("复制名称")).Chosen() {
		put(name)
	}
	switch len(addrs) {
	case 0:
	case 1:
		if m.Item(tr("复制地址")).Chosen() {
			put(addrs[0])
		}
	default:
		m.Submenu(tr("复制地址"), func(m *ui.Menu) {
			for _, s := range addrs {
				if m.Item(s).Chosen() {
					put(s)
				}
			}
		})
	}
}

// phoneControlling is whether the phone is connected to this computer now (on also says it is
// merely online on Tailscale).
func (a *App) phoneControlling(p myPhone) bool {
	if a.localHost == nil {
		return false
	}
	for _, cl := range a.localHost.ActiveClients() {
		if cl.DeviceID == p.id {
			return true
		}
	}
	return false
}

// The current address can change without changing the peer's node ID.
func phoneAddrs(p myPhone) []string {
	if p.tailnetIP == "" {
		return nil
	}
	return []string{p.tailnetIP}
}

// endpointHosts is the hosts of endpoints, each once.
func endpointHosts(eps []string) (out []string) {
	for _, ep := range eps {
		h := ""
		if u, err := url.Parse(ep); err == nil && u.Host != "" {
			h = u.Hostname()
		} else {
			h, _, _ = splitHost(ep)
		}
		if h != "" && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

func (a *App) hasPowerMenu() bool {
	return len(a.snapshot.Host.Power) > 0 || a.snapshot.Host.CanUnlock
}

// buildPowerMenu is the connected computer's 电源: unlocking, locking, sleep, restart.
func (a *App) buildPowerMenu(c *ui.Context, m *ui.Menu) {
	acts := a.snapshot.Host.Power
	has := func(act string) bool { return slices.Contains(acts, act) }
	if a.snapshot.Host.CanUnlock {
		_, saved := a.authStore.GetUnlockMeta(a.snapshot.Host.HostID)
		ulkLbl := tr("设置免密解锁…")
		if saved {
			ulkLbl = tr("修改解锁密码…")
		}
		if m.Item(ulkLbl).Chosen() {
			a.unlockPasswordDraft = ""
			a.unlockSaveChecked = true
			a.unlockShowPwd = false
			a.unlockBannerMsg = ""
			a.unlockSheetOpen = true
		}
		if len(acts) > 0 {
			m.Separator()
		}
	}
	if has(protocol.PowerLock) && m.Item(tr("锁定屏幕")).Chosen() {
		a.runRemotePower(c, protocol.PowerLock, tr("已锁定远端屏幕"))
	}
	if has(protocol.PowerDisplaySleep) && m.Item(tr("关闭显示器")).Chosen() {
		a.runRemotePower(c, protocol.PowerDisplaySleep, "")
	}
	if has(protocol.PowerSleep) && m.Item(tr("睡眠")).Chosen() {
		a.runRemotePower(c, protocol.PowerSleep, "")
	}
	if has(protocol.PowerRestart) || has(protocol.PowerShutdown) {
		m.Separator()
	}
	if has(protocol.PowerRestart) && m.Item(tr("重启…")).Chosen() {
		a.runRemotePower(c, protocol.PowerRestart, "")
	}
	if has(protocol.PowerShutdown) && m.Item(tr("关机…")).Danger().Chosen() {
		a.runRemotePower(c, protocol.PowerShutdown, "")
	}
}
