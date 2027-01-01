package uiapp

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/permissionflow"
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
	msg := tr("远程设备连接这台 Mac 后将无法查看屏幕画面")
	if a.permScreenOK {
		msg = tr("远程设备连接这台 Mac 后将无法进行点击与键盘输入")
	}
	ui.Row(c.Key("host-perm-alert")).FillWidth().Padding(10, 14).Gap(10).AlignItems(ui.Center).
		Background(t.Danger.Alpha(0.16)).Children(func() {
		sf(c, "exclamationmark.triangle.fill", svgShield, 18).Color(t.Danger)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Textf(c, tr("尚未授予 %s 权限"), quoted).FontSize(13.5).Bold().TextColor(t.Danger).SingleLine()
			ui.Text(c, msg+tr("。在「系统设置 › 隐私与安全性」里打开 SnowRemote 的开关。")).FontSize(12).TextColor(t.Text.Alpha(0.8))
		})
		if macButton(c.Key("host-perm-go"), tr("去授权…"), true).Shrink(0).Clicked() {
			a.triggerMissingPermissionsGuide()
		}
		a.permissionHelpButton(c)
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
				ui.Text(c, tr("屏幕录制：无法采集屏幕与窗口画面")).FontSize(12)
			}
			if !h.AccessibilityGranted {
				ui.Text(c, tr("辅助功能：无法执行鼠标点击与键盘输入")).FontSize(12)
			}
			ui.Text(c, tr("在那台 Mac 的「系统设置 › 隐私与安全性」中允许 SnowRemote。若已开启，请在那台 Mac 上重新启动 SnowRemote。")).FontSize(12).TextColor(t.TextMuted)
		})
	})
}

// onThisMacPrefs: the page is 设置 › 通用, whose top card speaks of the permissions.
func (a *App) onThisMacPrefs() bool {
	return a.desktop && macStyle && a.page == navPreferences && desktopPrefsPage(a.prefsSub) == "general"
}

func (a *App) permissionHelpButton(c *ui.Context) {
	if macButton(c.Key("perm-help"), tr("已开启但仍无效？"), false).Shrink(0).Clicked() {
		a.perms.helpOpen = true
	}
}

// Opening help never resets TCC. Let the user inspect each missing permission separately.
func (a *App) renderPermissionHelp(c *ui.Context) {
	if len(a.hostPermsMissing()) == 0 {
		a.perms.helpOpen = false
		return
	}
	macDialog(c, &a.perms.helpOpen, tr("检查这台 Mac 的权限"),
		tr("如果刚打开开关，请先重新启动 SnowRemote。重启会断开当前连接。"), func() {
			ui.Text(c, tr("重启后仍无效？请确认授权的是当前运行的 SnowRemote。如果开关已打开，可单独重置对应权限，再按提示授权。")).FontSize(13).LineHeight(1.45)
			row := func(title string, p permissionflow.Permission) {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, title).FontSize(13).Grow(1).MinWidth(0)
					if macButton(c.Key("inspect-"+title), tr("打开系统设置"), false).Shrink(0).Clicked() {
						if err := permissionflow.OpenSettings(p); err != nil {
							c.Toast(tr("请手动打开「系统设置 › 隐私与安全性」"))
						}
					}
					if macButton(c.Key("reset-"+string(p)), tr("重置授权…"), false).Shrink(0).Clicked() {
						a.askPermissionReset(p)
					}
				})
			}
			if !a.permScreenOK {
				row(screenRecordingTitle(), permissionflow.ScreenRecording)
			}
			if !a.permAccessOK {
				row(accessibilityTitle(), permissionflow.Accessibility)
			}
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("perm-close"), tr("关闭"), false).Clicked() {
					a.perms.helpOpen = false
				}
				if macButton(c.Key("perm-restart"), tr("重新启动 SnowRemote"), true).Clicked() {
					a.relaunchSelf(0)
				}
			})
		})
}

func (a *App) askPermissionReset(p permissionflow.Permission) {
	if !a.perms.resetting {
		a.perms.resetTarget = p
		a.perms.resetOpen = true
	}
}

func (a *App) renderPermissionReset(c *ui.Context) {
	p := a.perms.resetTarget
	if (p == permissionflow.ScreenRecording && a.permScreenOK) ||
		(p == permissionflow.Accessibility && a.permAccessOK) {
		a.perms.resetOpen = false
		return
	}
	macDialog(c, &a.perms.resetOpen, fmt.Sprintf(tr("重置「%s」授权？"), p.Title()),
		tr("这会清除 SnowRemote 的这项授权记录。你需要重新授权，其他权限保持不变。"), func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("reset-cancel"), tr("取消"), false).Clicked() {
					a.perms.resetOpen = false
				}
				if macButton(c.Key("reset-confirm"), tr("确认重置"), true).Clicked() {
					a.perms.resetOpen = false
					a.perms.helpOpen = false
					a.resetStaleTCCAndGuide(p)
				}
			})
		})
}
