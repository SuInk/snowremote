package uiapp

import (
	"errors"
	"log"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
)

// Only the Windows app inside an active RDP session offers the handoff.
// There is no remote command or persistent opt-in.
var (
	activeRDP       = platform.ActiveRDP
	returnToConsole = platform.ReturnToConsole
)

type rdpUI struct {
	ask, busy bool
	err       string
}

func (a *App) rdpRow(c *ui.Context) {
	sub := tr("结束 RDP 连接，保留打开的程序，继续用 SnowRemote 控制。")
	if a.rdp.err != "" {
		sub = tr("未能交回本机，请检查管理员权限后重试。") + " " + a.rdp.err
	}
	macSettingRow(c, tr("Windows 远程桌面 (RDP)"), sub, func() {
		if a.rdp.busy {
			ui.Spinner(c)
		} else if macButton(c.Key("rdp-console"), tr("交回本机…"), false).Clicked() {
			a.rdp.ask = true
		}
	})
}

func (a *App) renderRDPConfirm(c *ui.Context) {
	if !activeRDP() {
		a.rdp.ask = false
		return
	}
	macDialog(c, &a.rdp.ask, tr("断开 RDP 并将桌面交回本机？"),
		tr("本机屏幕可能保持解锁，现场的人可以查看和操作你的桌面。请确认这台电脑所在的环境安全。"), func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("rdp-cancel"), tr("取消"), false).Clicked() {
					a.rdp.ask = false
				}
				if macButton(c.Key("rdp-confirm"), tr("断开并交回本机"), true).Clicked() {
					a.rdp = rdpUI{busy: true}
					go func() {
						err := returnToConsole()
						a.runUI(func() {
							a.rdp.busy = false
							if err != nil && !errors.Is(err, platform.ErrAdminDeclined) {
								log.Printf("RDP: %v", err)
								a.rdp.err = err.Error()
							}
						})
					}()
				}
			})
		})
}

func sessionHelp() string {
	return tr("请稍候。若未显示登录界面，请用同一账号登录本机或重新连接 RDP，在 Windows 端 SnowRemote「设置 › 通用」中开启或更新「控制管理员窗口和锁屏」。")
}

func sessionOverlay(c *ui.Context) {
	ui.Column(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Padding(24).Center().Gap(10).
		Background(ui.Hex("#111725")).Children(func() {
		ui.Text(c, tr("Windows 会话已断开")).FontSize(17).Bold().TextColor(ui.RGB(255, 255, 255))
		ui.Text(c, sessionHelp()).MaxWidth(400).FontSize(13).LineHeight(1.5).TextColor(ui.RGB(215, 222, 235))
	})
}
