package uiapp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/wgnet"
)

// wireguardUI is what the WireGuard settings section keeps between frames.
type wireguardUI struct {
	status  wgnet.Status
	unwatch func()
	editing bool
	draft   string
	err     string
}

func (a *App) wireguardPath() string {
	dir := a.configDir
	if dir == "" {
		dir = auth.DefaultConfigDir()
	}
	return filepath.Join(dir, "wireguard.conf")
}

func (a *App) wireguardConfig() string {
	b, _ := os.ReadFile(a.wireguardPath())
	return string(b)
}

// startWireGuard joins the saved WireGuard network. The computer side serves on it too
// (host.Server registers with wgnet.Serve), so the configuration's peers reach this Mac.
func (a *App) startWireGuard() {
	if a.wg.unwatch == nil {
		a.wg.unwatch = wgnet.Watch(func(st wgnet.Status) {
			a.runUI(func() { a.wg.status = st })
		})
	}
	conf := a.wireguardConfig()
	if strings.TrimSpace(conf) == "" {
		return
	}
	go func() {
		err := wgnet.Start(conf)
		a.runUI(func() {
			a.wg.err = ""
			if err != nil {
				a.wg.err = err.Error()
			}
		})
	}()
}

// wireguardTemplate is a configuration to fill in, with a fresh key for this Mac.
func wireguardTemplate() string {
	priv, pub := wgnet.NewKey()
	return fmt.Sprintf(tr("# 这台 Mac 的公钥：%s\n# 请将其添加到对端（服务器或另一台设备）的 [Peer] 配置中。\n")+"[Interface]\nPrivateKey = %s\nAddress = 10.8.0.2/24\n\n"+tr("# 对端名称\n[Peer]\nPublicKey = 对端公钥\nAllowedIPs = 10.8.0.0/24\nEndpoint = 对端地址:51820\nPersistentKeepalive = 25\n"), pub, priv)
}

func (a *App) renderWireGuardSection(c *ui.Context) {
	t := c.Theme()
	st := a.wg.status
	conf := a.wireguardConfig()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		title, sub := "WireGuard", tr("通过自建 WireGuard 网络连接")
		if !a.desktop {
			sectionHeader(c, "WireGuard", "")
			title, sub = tr("内置 WireGuard"), tr("配置里列出的设备可以直接连这台 Mac，无需配对。")
		}
		groupedCard(c, func() {
			macSettingRow(c, title, sub, func() {
				on := a.settings.WireGuardOn
				if macSwitch(c.Key("wg-sw"), &on).Label(title).Changed() {
					a.settings.WireGuardOn = on
					a.saveSettings()
					if on {
						if strings.TrimSpace(conf) == "" {
							a.wg.editing, a.wg.draft = true, wireguardTemplate()
						}
						a.startWireGuard()
					} else {
						a.wg.editing = false
						go wgnet.Stop()
					}
				}
			})
			if !a.settings.WireGuardOn {
				return
			}
			macRowDivider(c)
			title, sub, col := tr("尚未配置"), tr("粘贴一份 wg-quick 配置（.conf），或从模板开始。"), t.Warning
			if strings.TrimSpace(conf) != "" {
				switch st.State {
				case wgnet.StateRunning:
					online := 0
					for _, p := range st.Peers {
						if p.Online {
							online++
						}
					}
					title, col = tr("已连接"), t.Success
					if len(st.Addresses) > 0 {
						title += " · " + st.Addresses[0]
					}
					sub = fmt.Sprintf(tr("%d 个对端，%d 个最近握手过"), len(st.Peers), online)
				case wgnet.StateError:
					title, col, sub = tr("连接出错"), t.Danger, st.Error
				case wgnet.StateStarting:
					title, sub = tr("正在启动…"), ""
				default:
					title, sub = tr("已关闭"), ""
				}
			}
			if a.wg.err != "" {
				title, col, sub = tr("连接出错"), t.Danger, a.wg.err
			}
			ui.Row(c).FillWidth().MinHeight(44).Padding(8, 16).Gap(10).AlignItems(ui.Center).Children(func() {
				statusDot(c, col)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, title).FontSize(13)
					if sub != "" {
						ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted)
					}
				})
				if !a.wg.editing && macButton(c.Key("wg-edit"), tr("编辑配置…"), strings.TrimSpace(conf) == "").Clicked() {
					a.wg.editing, a.wg.draft = true, conf
					if strings.TrimSpace(conf) == "" {
						a.wg.draft = wireguardTemplate()
					}
				}
			})
			if st.State == wgnet.StateRunning && st.PublicKey != "" {
				macRowDivider(c)
				key := st.PublicKey
				if len(key) > 12 {
					key = key[:12] + "…"
				}
				macSettingRow(c, tr("这台 Mac 的公钥"), key, func() {
					if macButton(c.Key("wg-copy-key"), tr("复制"), false).Clicked() {
						c.WriteClipboard(st.PublicKey)
						c.Toast(tr("已复制"))
					}
				})
			}
			if a.wg.editing {
				macRowDivider(c)
				ui.Column(c).FillWidth().Padding(10, 16).Gap(8).Children(func() {
					macField(c, ui.TextArea(c.Key("wg-text"), &a.wg.draft).
						Placeholder(tr("粘贴 wg-quick 配置：[Interface] 和 [Peer]")).Label(tr("WireGuard 配置")).
						Font("monospace").FontSize(11)).Height(220).FillWidth()
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						if macButton(c.Key("wg-template"), tr("填入模板"), false).Clicked() {
							a.wg.draft = wireguardTemplate()
						}
						ui.Spacer(c)
						if macButton(c.Key("wg-cancel"), tr("取消"), false).Clicked() {
							a.wg.editing, a.wg.err = false, ""
						}
						if macButton(c.Key("wg-save"), tr("保存并连接"), true).Clicked() {
							if _, err := wgnet.Parse(a.wg.draft); err != nil {
								a.wg.err = err.Error()
							} else if err := os.WriteFile(a.wireguardPath(), []byte(a.wg.draft), 0o600); err != nil {
								a.wg.err = err.Error()
							} else {
								a.wg.editing, a.wg.err = false, ""
								a.startWireGuard()
							}
						}
					})
				})
			}
		})
		if a.settings.WireGuardOn && st.State == wgnet.StateRunning && len(st.Peers) > 0 {
			a.renderWireGuardPeers(c, st)
		}
	})
}

// renderWireGuardPeers lists the configuration's peers: the name, its address, and whether it
// shook hands lately.
func (a *App) renderWireGuardPeers(c *ui.Context, st wgnet.Status) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(8).Padding(16, 0, 0, 0).Children(func() {
		sectionHeader(c, tr("WireGuard 对端"), fmt.Sprint(len(st.Peers)))
		groupedCard(c, func() {
			for i, p := range st.Peers {
				if i > 0 {
					macRowDivider(c)
				}
				ui.Row(c).FillWidth().MinHeight(40).Padding(6, 16).Gap(10).AlignItems(ui.Center).Children(func() {
					sf(c, "laptopcomputer", svgLaptop, 15).Color(t.TextMuted)
					ui.Text(c, p.Name).FontSize(13).SingleLine().Shrink(1).MinWidth(0)
					ui.Spacer(c)
					if len(p.AllowedIPs) > 0 {
						ui.Text(c, p.AllowedIPs[0]).FontSize(12).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
					}
					way, col := tr("未握手"), t.TextMuted
					if p.Online {
						way, col = tr("在线"), t.Success
					} else if p.LastHandshake > 0 {
						way = fmt.Sprintf(tr("%s前"), shortAgo(time.Since(time.Unix(p.LastHandshake, 0))))
					}
					ui.Box(c).Padding(2, 8).Radius(999).Background(col.Alpha(0.14)).Shrink(0).Children(func() {
						ui.Text(c, way).FontSize(11).FontWeight(500).TextColor(col).SingleLine()
					})
				})
			}
		})
	})
}

func shortAgo(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf(tr("%d 分钟"), int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(tr("%d 小时"), int(d.Hours()))
	default:
		return fmt.Sprintf(tr("%d 天"), int(d.Hours()/24))
	}
}
