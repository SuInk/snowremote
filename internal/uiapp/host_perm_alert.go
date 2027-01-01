package uiapp

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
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
		a.checkPermissionSignature()
	}
}

// Opening help never resets TCC. Let the user inspect each missing permission separately.
func (a *App) renderPermissionHelp(c *ui.Context) {
	if a.localHost == nil || a.simulateMobile {
		a.perms.helpOpen = false
		return
	}
	macDialog(c, &a.perms.helpOpen, tr("检查这台 Mac 的权限"),
		tr("授权后请重启应用，重启会断开当前连接。"), func() {
			if a.perms.signature != "" {
				ui.Text(c, a.perms.signature).FontSize(12.5).TextColor(c.Theme().Warning)
				if macButton(c.Key("perm-reveal"), tr("在访达中显示当前应用"), false).Clicked() {
					if path := runningBundle(); path != "" {
						mygo.Shell.ShowItemInFolder(path)
					} else {
						c.Toast(tr("找不到当前应用，请从「应用程序」打开 SnowRemote。"))
					}
				}
			}
			a.permissionHelpRow(c, permissionflow.ScreenRecording, a.triggerPermissionGuide)
			a.permissionHelpRow(c, permissionflow.Accessibility, a.triggerPermissionGuide)
			if a.perms.resetResult != "" {
				ui.Text(c, a.perms.resetResult).FontSize(12)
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

// Request the selected permission even if the combined guide is waiting for the other one.
// Opening Settings alone does not put SnowRemote in Recently Requested on macOS 27.3.
func (a *App) permissionHelpRow(c *ui.Context, p permissionflow.Permission, guide func(permissionflow.Permission)) {
	ui.Row(c.Key("permission-" + string(p))).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ok, status, failed := a.permScreenOK, a.perms.screenStatus, a.perms.screenFailed
		if p == permissionflow.Accessibility {
			ok, status, failed = a.permAccessOK, a.perms.accessStatus, a.perms.accessFailed
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, p.Title()).FontSize(13)
			col := c.Theme().Warning
			if ok && !failed && status != permissionflow.Denied {
				col = c.Theme().Success
			}
			ui.Text(c, permissionStatusLabel(ok, status, failed)).FontSize(12).TextColor(col)
		})
		if ok {
			return
		}
		if macButton(c.Key("guide-"+string(p)), tr("授权…"), true).Shrink(0).Clicked() {
			guide(p)
		}
		if macButton(c.Key("reset-"+string(p)), tr("重置授权…"), false).Shrink(0).Clicked() {
			a.askPermissionReset(p)
		}
	})
}
