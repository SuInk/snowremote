package uiapp

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// inputBlockedBy is the window that keeps the connected computer from taking the mouse and keys
// (HostInfo.InputBlockedBy), "" when none does or its notice was closed.
func (a *App) inputBlockedBy() string {
	by := a.snapshot.Host.InputBlockedBy
	if by != a.blockedClosed {
		a.blockedClosed = "" // another window, or none for a while: it is said again
	}
	if a.conn == nil || a.settings.ViewOnly || by == a.blockedClosed {
		return ""
	}
	return by
}

// renderInputBlocked says over the picture why nothing happens, and what to do about it. It is beside
// the picture's element, not in it: that one takes every click made inside it for the computer.
func (a *App) renderInputBlocked(c *ui.Context) {
	by := a.inputBlockedBy()
	if by == "" || a.streamBitmap == nil || a.snapshot.Host.ScreenLocked || a.lockOpening(c) {
		return
	}
	ui.Row(c).Absolute().Left(0).Right(0).Bottom(16).Padding(0, 16).Justify(ui.Center).Children(func() {
		ui.Row(c.Key("ds-blocked")).MaxWidth(500).MinWidth(0).Padding(11, 8, 11, 14).Gap(11).Radius(12).AlignItems(ui.Start).
			Background(ui.RGBA(18, 18, 20, 0.92)).Border(1, ui.RGBA(255, 255, 255, 0.16)).Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.4)).Children(func() {
			ui.Box(c).Shrink(0).Padding(1, 0, 0, 0).Children(func() {
				sf(c, "exclamationmark.shield", svgShield, 16).Color(ui.RGB(255, 179, 64))
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, tr("鼠标键盘暂时没反应")).FontSize(13).FontWeight(600).TextColor(ui.RGB(245, 245, 248))
				reason := tr("Windows 未能执行这次操作，可能需要管理员权限。")
				if by != "?" {
					reason = fmt.Sprintf(tr("「%s」以管理员身份运行，Windows 可能会阻止远程操作。"), shortName(by))
				}
				ui.Text(c, reason).
					FontSize(12).TextColor(ui.RGBA(235, 235, 240, 0.85))
				ui.Text(c, tr("请在被控电脑上打开 SnowRemote，按提示开启或重新授权「控制管理员窗口和锁屏」，然后重试。")).
					FontSize(12).TextColor(ui.RGBA(235, 235, 240, 0.85))
			})
			x := ui.ButtonBase(c.Key("ds-blocked-close")).Size(24, 24).Shrink(0).Radius(12).Center().Label(tr("关闭提示")).FocusRing(false)
			if x.Hovered() {
				x.Background(ui.RGBA(255, 255, 255, 0.14))
			}
			x.Children(func() { sf(c, "xmark", svgClose, 10).Color(ui.RGBA(235, 235, 240, 0.7)) })
			if x.Clicked() {
				a.blockedClosed = by
				a.dsFocus = true
			}
		})
	})
}

// shortName is a window's name, cut to fit a sentence.
func shortName(s string) string {
	if r := []rune(s); len(r) > 24 {
		return string(r[:23]) + "…"
	}
	return s
}
