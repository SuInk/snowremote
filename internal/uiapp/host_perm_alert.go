package uiapp

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - This Mac lacks a permission
//
// While this Mac lets other devices in and macOS hasn't granted it 屏幕录制 or 辅助功能, they
// connect but see nothing, or can't click: a strip atop every page says so, with the way to
// grant it, and the sidebar's 共享这台 Mac row turns red. The permissions are checked every
// 0.8 s (startBackgroundLoops), so the strip goes once they are granted.

// hostPermsMissing names the permissions this Mac's host still lacks, while it is on.
func (a *App) hostPermsMissing() []string {
	if runtime.GOOS != "darwin" || a.simulateMobile || a.localHost == nil {
		return nil
	}
	var out []string
	if !a.permScreenOK {
		out = append(out, screenRecordingTitle())
	}
	if !a.permAccessOK {
		out = append(out, accessibilityTitle())
	}
	return out
}

// renderHostPermAlert is the strip atop the page while a permission is missing.
func (a *App) renderHostPermAlert(c *ui.Context) {
	missing := a.hostPermsMissing()
	if len(missing) == 0 || a.onThisMacPrefs() || a.onThisMacsPage() {
		return // the page says it in its own card
	}
	t := c.Theme()
	for i, m := range missing {
		missing[i] = fmt.Sprintf(tr("「%s」"), m)
	}
	quoted := strings.Join(missing, tr("和"))
	msg := tr("别的设备连上这台 Mac 也看不到画面")
	if a.permScreenOK {
		msg = tr("别的设备连上这台 Mac 也点不了、打不了字")
	}
	ui.Row(c.Key("host-perm-alert")).FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Center).
		Background(t.Danger.Alpha(0.16)).Children(func() {
		sf(c, "exclamationmark.triangle.fill", svgShield, 18).Color(t.Danger)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Textf(c, tr("还没授权 %s"), quoted).FontSize(13.5).Bold().TextColor(t.Danger).SingleLine()
			ui.Text(c, msg+tr("。在「系统设置 › 隐私与安全性」里打开 AnyRemote 的开关。")).FontSize(12).TextColor(t.Text.Alpha(0.8))
		})
		next := permissionflow.ScreenRecording
		if a.permScreenOK {
			next = permissionflow.Accessibility
		}
		if macButton(c.Key("host-perm-go"), tr("去授权…"), true).Shrink(0).Clicked() {
			a.triggerPermissionGuide(next)
		}
		if !a.permScreenOK {
			// macOS only tells a running app about 屏幕录制 once it is opened again.
			if macButton(c.Key("host-perm-relaunch"), tr("已打开，重新启动"), false).Shrink(0).Tooltip(tr("打开屏幕录制后，要重新启动 AnyRemote 才生效")).Clicked() {
				a.relaunchSelf(0)
			}
		}
	})
}

// onThisMacsPage: the page is this Mac's own 主页 or 窗口, whose card has the permissions.
func (a *App) onThisMacsPage() bool {
	if !a.desktop || !a.isControllingLocalMac() {
		return false
	}
	return a.page == navWindows || a.page == navDevices && a.deviceSel == "pc:"+a.snapshot.Host.HostID
}

// remotePermsNeeded: h is a Mac without 屏幕录制 or 辅助功能. Other systems have no such switches.
func remotePermsNeeded(h protocol.HostInfo) bool {
	return h.OS == "darwin" && h.HasGUI && (!h.ScreenRecordingGranted || !h.AccessibilityGranted)
}

// renderRemotePermsNeeded says what another Mac hasn't been granted and where to grant it, like the
// phones' card.
func renderRemotePermsNeeded(c *ui.Context, h protocol.HostInfo) {
	if !remotePermsNeeded(h) {
		return
	}
	t := c.Theme()
	ui.Row(c.Key("remote-perms")).FillWidth().Padding(12, 16).Gap(12).Radius(12).AlignItems(ui.Start).
		Background(t.Warning.Alpha(0.10)).Border(1, t.Warning.Alpha(0.35)).Children(func() {
		sf(c, "exclamationmark.shield", svgShield, 18).Color(t.Warning)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Textf(c, tr("%s 缺少权限"), h.Hostname).FontSize(13).Bold()
			if !h.ScreenRecordingGranted {
				ui.Text(c, tr("屏幕录制：看不到画面")).FontSize(12)
			}
			if !h.AccessibilityGranted {
				ui.Text(c, tr("辅助功能：点击和打字都用不了")).FontSize(12)
			}
			ui.Text(c, tr("在那台电脑上打开「系统设置 › 隐私与安全性」，在对应的项目里打开 AnyRemote；已经打开的，先关掉再重新打开。")).FontSize(12).TextColor(t.TextMuted)
		})
	})
}

// onThisMacPrefs: the page is 设置 › 通用, whose top card speaks of the permissions.
func (a *App) onThisMacPrefs() bool {
	return a.desktop && macStyle && a.page == navPreferences && desktopPrefsPage(a.prefsSub) == "general"
}
