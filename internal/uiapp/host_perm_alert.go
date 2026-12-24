package uiapp

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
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
	if len(missing) == 0 || a.onThisMacPrefs() {
		return // 设置 › 通用 says it in its own card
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

// onThisMacPrefs: the page is 设置 › 通用, whose top card speaks of the permissions.
func (a *App) onThisMacPrefs() bool {
	return a.desktop && macStyle && a.page == navPreferences && desktopPrefsPage(a.prefsSub) == "general"
}
