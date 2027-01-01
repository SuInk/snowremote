package uiapp

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
)

// MARK: - 设置 › 账号 › AnyRemote 账号, beside the sidebar
//
// Laid out as the phones' page: the picture in the middle, the nickname, the ways to sign in, the
// account's devices, and on pages of their own the other ways and the sign-in history. The narrow
// layout has renderAccountPage.

// accountWays names the ways the account signs in: "GitHub、Google 登录".
func (a *App) accountWays() string {
	var ways []string
	for _, i := range a.acctStatus.Identities {
		if n := signInMethodName(i.Provider); n != "" && !slices.Contains(ways, n) {
			ways = append(ways, n)
		}
	}
	if len(ways) == 0 {
		_, sub, _ := a.accountSummary()
		return sub
	}
	return fmt.Sprintf(tr("%s 登录"), strings.Join(ways, tr("、")))
}

// accountNotes says what the last change came to, if there is something to say.
func (a *App) accountNotes(c *ui.Context) {
	if a.acctErr != "" || a.acctNote != "" {
		ui.Column(c).FillWidth().Gap(4).Padding(0, 2).Children(func() { a.accountMessages(c) })
	}
}

func (a *App) renderAnyRemotePrefs(c *ui.Context) {
	a.freshenAccount()
	t := c.Theme()
	active := a.accountActive()
	a.accountNotes(c)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		groupedCard(c, func() {
			if a.acctNameEdit {
				trimmed := strings.TrimSpace(a.acctNameDraft)
				n := utf8.RuneCountInString(trimmed)
				over := n > maxProfileNameRunes
				placeholder := firstNonEmpty(a.accountName(), tr("最多 32 个字"))
				ui.Column(c).FillWidth().Padding(10, 16).Gap(6).Children(func() {
					ui.Row(c).FillWidth().MinHeight(48).Gap(12).AlignItems(ui.Center).Children(func() {
						a.accountPictureButton(c, 48, active)
						in := macField(c, ui.TextInput(c.Key("acct-name"), &a.acctNameDraft).Autocorrect(false).
							Placeholder(placeholder).Label(tr("昵称"))).Height(28).Grow(1)
						in.AutoFocus()
						in.OnShortcut(0, ui.KeyEscape, func() {
							if !a.acctNameBusy {
								a.cancelEditName()
							}
						})
						if macButton(c.Key("acct-name-cancel"), tr("取消"), false).Disabled(a.acctNameBusy).Clicked() {
							a.cancelEditName()
						}
						saveLabel := tr("保存")
						if a.acctNameBusy {
							saveLabel = tr("保存中…")
						}
						if macButton(c.Key("acct-name-save"), saveLabel, true).Disabled(a.acctNameBusy || over).Clicked() || (!a.acctNameBusy && !over && in.Submitted()) {
							a.saveName(a.acctNameDraft)
						}
					})
					ui.Row(c).FillWidth().Padding(0, 0, 0, 60).Gap(8).AlignItems(ui.Center).Children(func() {
						if macButton(c.Key("acct-avatar-pick"), tr("更换头像…"), false).Disabled(a.acctAvatarBusy).Clicked() {
							a.pickAvatar()
						}
						if a.acctStatus.AvatarURL != "" && macButton(c.Key("acct-avatar-rm"), tr("移除头像"), false).Disabled(a.acctAvatarBusy).Clicked() {
							a.setAvatar(nil)
						}
					})
					if over {
						ui.Text(c, fmt.Sprintf(tr("已超出 %d / 32 字"), n)).FontSize(11.5).TextColor(t.Danger).Padding(0, 0, 0, 60)
					} else if n > 20 {
						ui.Text(c, fmt.Sprintf("%d / %d", n, maxProfileNameRunes)).FontSize(11.5).TextColor(t.TextMuted).Padding(0, 0, 0, 60)
					}
				})
				return
			}
			accountHeadRow(c, func() { a.accountPictureButton(c, 48, active) }, a.accountName(), "", func() {
				if active && macButton(c.Key("acct-name-edit"), tr("编辑"), false).Clicked() {
					a.editAccountName()
				}
			})
		})
		ui.Text(c, tr("只在你自己的设备上显示")).FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
	})
	if a.acctHostErr != "" && active {
		ui.Text(c, tr("本机被控还没用上账号设备列表：")+a.acctHostErr).FontSize(12.5).TextColor(t.Warning)
	}

	switch a.acctStatus.DeviceStatus {
	case "":
		ui.Text(c, tr("正在读取账号…")).FontSize(13).TextColor(t.TextMuted).Padding(0, 2)
	case account.StatusPending:
		a.renderPendingDevice(c)
	default:
		a.renderSignInMethods(c, waysBound)
		a.renderAccountDevices(c)
		if len(a.acctSignIns) > 0 {
			prefsRows(c, func(c *ui.Context) {
				if prefsLinkRow(c, "acct-signins", tr("登录记录"), tr("谁在什么时候登录过这个账号")) {
					a.OpenPreferences()
					a.prefsSub = "signins"
				}
			})
		}
		a.renderAccountSecurity(c)
	}
	if dangerRow(c, "acct-out", tr("退出登录")) {
		a.askSignOut()
	}
}

// renderAccountDevices lists the account's devices, to remove one.
func (a *App) renderAccountDevices(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("账号里的设备"), "")
		groupedCard(c, func() {
			for i, d := range a.accountDevices() {
				if i > 0 {
					ui.Divider(c).Margin(0, 0, 0, 52)
				}
				a.accountDeviceRow(c, d, true)
			}
		})
		ui.Text(c, tr("移除后该设备会退出账号。SnowRemote 账号用于设备自动互信；跨网连接请搭配内置 Tailscale。")).FontSize(macOr(12, 12.5)).TextColor(c.Theme().TextMuted).Padding(0, macOr(2, 4))
	})
}

// prefsLinkRow is a row that opens a page; all of it is the button.
func prefsLinkRow(c *ui.Context, key, title, sub string) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(44).Padding(8, 16).Gap(12).
		AlignItems(ui.Center).Label(title).FocusRing(false)
	if b.Hovered() {
		b.Background(t.Text.Alpha(0.04))
	}
	b.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13)
			if sub != "" {
				ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
		})
		sf(c, "chevron.right", svgChevronRight, 11).Color(t.TextMuted)
	})
	return b.Clicked()
}

// accountsMark is the picture for who is signed in, on either account; nobody's is a person.
func (a *App) accountsMark(c *ui.Context, size float32) {
	if !a.signedIn() && a.tailnetSignedIn() {
		if x, ok := a.tailnetAccount(); ok {
			circlePicture(c, size, a.tailnetPicture(x), tailnetAccountName(x))
			return
		}
	}
	a.accountAvatar(c, size)
}

// adminConsoleURL is the account service's admin console, for an account that may use it; "" for others.
func (a *App) adminConsoleURL() string {
	p := a.acctStatus.AdminPath
	// A path on the service, whatever it sent: nothing else is opened from here.
	if !a.signedIn() || !strings.HasPrefix(p, "/admin") {
		return ""
	}
	return strings.TrimRight(a.accountService(), "/") + p
}

// renderAccountsPrefs is 设备互联, matching mobile's calm hierarchy: SnowRemote & Tailscale accounts
// grouped in one card at the top, followed by linked devices, other networks, and local permissions.
func (a *App) renderAccountsPrefs(c *ui.Context) {
	t := c.Theme()
	a.freshenAccount()
	a.followTailnetLogin(c, a.tn.status)
	tx, tailnetOK := a.tailnetAccount()

	var accountRows []func(*ui.Context)
	accountRows = append(accountRows, func(c *ui.Context) {
		if !a.signedIn() {
			ui.Row(c).FillWidth().MinHeight(56).Padding(10, 16).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(32, 32).Radius(16).Shrink(0).Center().Background(t.Text.Alpha(0.08)).Children(func() {
					sf(c, "person.crop.circle", svgUser, 17).Color(t.Text.Alpha(0.72))
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, tr("登录 SnowRemote")).FontSize(13).FontWeight(600).SingleLine()
					ui.Text(c, tr("同一账号设备自动互信；跨网搭配内置 Tailscale")).FontSize(11.5).TextColor(t.TextMuted)
				})
				if macButton(c.Key("tailnet-anyremote"), tr("登录…"), true).Clicked() {
					a.openSignIn()
				}
			})
			return
		}
		name := firstNonEmpty(a.accountName(), a.settings.AccountUser, tr("SnowRemote 账号"))
		b := ui.ButtonBase(c.Key("prefs-anyremote")).FillWidth().MinHeight(52).Padding(8, 16).Gap(12).
			AlignItems(ui.Center).Label(name).FocusRing(false)
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.04))
		}
		b.Children(func() {
			a.accountAvatar(c, 32)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, name).FontSize(13).FontWeight(500).SingleLine()
				ui.Text(c, a.accountWays()).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			})
			sf(c, "chevron.right", svgChevronRight, 11).Color(t.TextMuted)
		})
		if b.Clicked() {
			a.openAccountPage()
		}
	})
	switch {
	case tailnetOK:
		accountRows = append(accountRows, func(c *ui.Context) { a.tailnetAccountRow(c, tx) })
	case a.tn.adding:
		accountRows = append(accountRows, func(c *ui.Context) {
			sub := firstNonEmpty(a.tailnetTrouble(), tr("请在浏览器里完成登录…"))
			macSettingRow(c, tr("正在登录"), sub, func() {
				if macButton(c.Key("tailnet-add-cancel"), tr("取消"), false).Clicked() {
					a.changeTailnet("cancel", "")
				}
			})
		})
	default:
		accountRows = append(accountRows, func(c *ui.Context) {
			ui.Row(c).FillWidth().MinHeight(56).Padding(10, 16).Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(32, 32).Radius(16).Shrink(0).Center().Background(t.Text.Alpha(0.08)).Children(func() {
					sf(c, "globe", svgNetwork, 16).Color(t.Text.Alpha(0.72))
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, tr("登录 Tailscale")).FontSize(13).FontWeight(600).SingleLine()
					ui.Text(c, tr("应用内置节点，无需安装 Tailscale 客户端")).FontSize(11.5).TextColor(t.TextMuted)
				})
				if macButton(c.Key("tailnet-add"), tr("登录…"), a.signedIn()).Clicked() {
					a.changeTailnet("add", "")
				}
			})
		}, func(c *ui.Context) {
			if prefsLinkRow(c, "tailnet-own", tr("用自建服务器"), tr("自己用 Headscale 搭的")) {
				a.prefsSub = "tailnet-add"
			}
		})
	}
	if u := a.adminConsoleURL(); u != "" {
		accountRows = append(accountRows, func(c *ui.Context) {
			if prefsLinkRow(c, "prefs-admin", tr("管理后台"), tr("在浏览器里打开")) {
				c.OpenURL(u)
			}
		})
	}
	prefsSection(c, tr("账号"), func() {
		prefsRows(c, accountRows...)
	})
	if a.group != nil {
		a.renderDeviceGroup(c)
	}
	prefsSection(c, tr("其他网络"), func() {
		prefsRows(c, func(c *ui.Context) {
			if prefsLinkRow(c, "prefs-wireguard", "WireGuard", a.wireguardSummary()) {
				a.prefsSub = "wireguard"
			}
		}, a.systemNetworkRow)
	})
	a.renderConnectPrefs(c)
}
