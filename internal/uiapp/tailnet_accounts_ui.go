package uiapp

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/accountsession"
	"anyremote/internal/devname"
	"anyremote/internal/tailnet"
)

// MARK: - The Tailscale account
//
// This computer is signed in to one, at Tailscale's own server or a self-hosted one (Headscale). To use
// another, sign out of it first. The phones keep several (tailnet.Accounts).

// tailnetAddWait is how long a sign-in in the browser may take. This computer can't be reached over
// Tailscale meanwhile, so one given up on is dropped.
const tailnetAddWait = 10 * time.Minute

// tailnetDo signs in to an account, gives that up, or signs out. Tests replace it, so that no test starts a real node.
var tailnetDo = func(accts *tailnet.Accounts, op, arg string) error {
	switch op {
	case "add":
		return accts.Add(arg)
	case "cancel":
		return accts.Cancel()
	case "remove":
		return accts.Remove(arg)
	}
	return nil
}

func (a *App) tailnets() *tailnet.Accounts {
	if a.tn.accounts == nil {
		a.tn.accounts = tailnet.OpenAccounts(a.tailnetDir(), tailnet.Hostname(devname.Get(), a.authStore.Identity().DeviceID))
	}
	return a.tn.accounts
}

// tailnetAccount is the account signed in to, also while Tailscale is switched off.
func (a *App) tailnetAccount() (x tailnet.Account, ok bool) {
	list, active := a.tailnets().List()
	for _, y := range list {
		if y.ID == active {
			return y, true
		}
	}
	if len(list) > 0 {
		return list[0], true
	}
	if a.tailnetSignedIn() { // the node hasn't said who yet
		return tailnet.Account{Login: a.tailnetName(), ControlURL: a.settings.TailnetControlURL}, true
	}
	return x, false
}

func tailnetAccountName(x tailnet.Account) string {
	return firstNonEmpty(x.Name, x.Login, x.Tailnet, "Tailscale")
}

// tailnetServer is the self-hosted server the account is on, without its scheme; "" on Tailscale's own.
func tailnetServer(x tailnet.Account) string {
	if u, err := url.Parse(x.ControlURL); err == nil && u.Host != "" {
		return u.Host
	}
	return x.ControlURL
}

func (a *App) changeTailnet(op, arg string) {
	if !a.settings.TailnetOn {
		a.settings.TailnetOn = true
		a.saveSettings()
	}
	a.watchTailnet()
	if a.conn != nil && a.conn.Route() == "tailnet" {
		a.disconnectRemote() // it goes through the node that is about to change
	}
	a.tn.err, a.tn.adding, a.tn.wantLogin = "", op == "add", op == "add"
	st := tailnet.Current()
	a.tn.opened = st.AuthURL
	if op == "add" && st.ControlURL == tailnet.CleanControlURL(arg) {
		a.tn.opened = "" // Reopen the pending sign-in without making another node.
	}
	a.tn.page = nil
	a.tn.addSeq++
	switch seq := a.tn.addSeq; op {
	case "add":
		time.AfterFunc(tailnetAddWait, func() {
			a.runUI(func() {
				if a.tn.adding && a.tn.addSeq == seq {
					a.changeTailnet("cancel", "")
				}
			})
		})
	case "remove":
		a.settings.TailnetLogin = ""
		a.saveSettings()
	}
	accts := a.tailnets()
	go func() {
		err := tailnetDo(accts, op, arg)
		a.runUI(func() {
			if err != nil {
				a.tn.err = err.Error()
			}
		})
	}()
}

// tailnetPrefsSub is the page of 设置 the accounts are listed on.
func (a *App) tailnetPrefsSub() string {
	if a.desktop {
		return "account"
	}
	return "tailscale"
}

// tailnetSignOut leaves the account signed in to.
func (a *App) tailnetSignOut() {
	if x, _ := a.tailnetAccount(); x.ID != "" {
		a.changeTailnet("remove", x.ID)
		return
	}
	go func() {
		_ = tailnet.Logout()
		a.runUI(func() {
			if a.settings.TailnetOn {
				a.startTailnet()
			}
		})
	}()
}

func (a *App) renderTailnetAsk(c *ui.Context) {
	macDialog(c, &a.tn.askOpen, tr("退出这个 Tailscale 账号？"), tr("退出后，该账号下的设备将无法跨网连接这台电脑。再次使用需重新登录。"), func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if macButton(c.Key("tailnet-ask-cancel"), tr("取消"), false).Clicked() {
				a.tn.askOpen = false
			}
			if dangerButton(c, "tailnet-ask-go", tr("退出")) {
				a.tn.askOpen = false
				if a.prefsSub == "tailnet-account" {
					a.prefsSub = a.tailnetPrefsSub()
				}
				a.tailnetSignOut()
			}
		})
	})
}

// tailnetPicture is the account's picture once fetched, else nil.
func (a *App) tailnetPicture(x tailnet.Account) *ui.Bitmap {
	if !strings.HasPrefix(x.Picture, "https://") {
		return nil
	}
	if bmp, asked := a.tn.pictures[x.Picture]; asked {
		return bmp
	}
	if a.tn.pictures == nil {
		a.tn.pictures = map[string]*ui.Bitmap{}
	}
	addr := x.Picture
	a.tn.pictures[addr] = nil // asked for, once
	cacheDir := ""
	if a.authStore != nil && a.authStore.Dir() != "" {
		cacheDir = filepath.Join(a.authStore.Dir(), "avatars")
	}
	go func() {
		if raw, ok := accountsession.ReadAvatarCache(cacheDir, addr); ok {
			if bmp, err := ui.DecodeBitmap(raw); err == nil {
				a.runUI(func() { a.tn.pictures[addr] = bmp })
				return
			}
		}
		resp, err := (&http.Client{Timeout: 20 * time.Second}).Get(addr)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
		if err != nil || resp.StatusCode != http.StatusOK {
			return
		}
		accountsession.WriteAvatarCache(cacheDir, addr, raw)
		if bmp, err := ui.DecodeBitmap(raw); err == nil {
			a.runUI(func() { a.tn.pictures[addr] = bmp })
		}
	}()
	return nil
}

// circlePicture is a picture in a circle, else the first letter of name on a color of its own.
func circlePicture(c *ui.Context, size float32, bmp *ui.Bitmap, name string) {
	box := ui.Box(c).Size(size, size).Radius(size / 2).Shrink(0).Clip().Center()
	if bmp != nil {
		box.Children(func() { ui.Image(c, bmp).Size(size, size).Fit(ui.Cover).Label(tr("头像")) })
		return
	}
	colors := []string{"#7B4FCF", "#1F7A6B", "#0A6FE0", "#B4541F", "#A8326B"}
	n, letter := 0, "?"
	for i, r := range strings.TrimSpace(name) {
		if i == 0 {
			letter = strings.ToUpper(string(r))
		}
		n += int(r)
	}
	box.Background(ui.Hex(colors[n%len(colors)])).Children(func() {
		ui.Text(c, letter).FontSize(size * 0.44).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()
	})
}

// renderTailnetSummary is the account signed in to, which opens its page, or else the two ways to sign
// in: with Tailscale, or on a self-hosted server.
func (a *App) renderTailnetSummary(c *ui.Context) {
	a.followTailnetLogin(c, a.tn.status)
	x, ok := a.tailnetAccount()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("内置 Tailscale"), "")
		switch {
		case ok:
			prefsRows(c, func(c *ui.Context) { a.tailnetAccountRow(c, x) })
		case a.tn.adding:
			prefsRows(c, func(c *ui.Context) {
				sub := firstNonEmpty(a.tailnetTrouble(), tr("请在浏览器里完成登录…"))
				macSettingRow(c, tr("正在登录"), sub, func() {
					if macButton(c.Key("tailnet-add-cancel"), tr("取消"), false).Clicked() {
						a.changeTailnet("cancel", "")
					}
				})
			})
		default:
			prefsRows(c, func(c *ui.Context) {
				macSettingRow(c, tr("登录 Tailscale"), tr("应用内置节点，无需安装 Tailscale 客户端"), func() {
					if macButton(c.Key("tailnet-add"), tr("登录…"), true).Clicked() {
						a.changeTailnet("add", "")
					}
				})
			}, func(c *ui.Context) {
				if prefsLinkRow(c, "tailnet-own", tr("使用自建服务器"), tr("自建 Headscale 控制服务器")) {
					a.prefsSub = "tailnet-add"
				}
			})
		}
		if !ok {
			ui.Text(c, tr("登录后支持跨网络远程连接这台电脑")).FontSize(12).TextColor(c.Theme().TextMuted).Padding(0, 2)
		}
	})
}

// tailnetTrouble is what is wrong with the node, "" when nothing is.
func (a *App) tailnetTrouble() string {
	switch {
	case !a.settings.TailnetOn:
		return ""
	case a.tn.err != "":
		return a.tn.err
	case a.tn.status.State == tailnet.StateError:
		return a.tn.status.Error
	}
	return ""
}

// tailnetLapsed: the server wants the account in use signed in to again.
func (a *App) tailnetLapsed() bool {
	return a.settings.TailnetOn && a.tn.status.State == tailnet.StateNeedsLogin
}

func (a *App) tailnetAccountRow(c *ui.Context, x tailnet.Account) {
	t := c.Theme()
	name, state, lapsed := tailnetAccountName(x), "", a.tailnetLapsed()
	switch msg := a.tailnetTrouble(); {
	case msg != "":
		state = msg
	case !a.settings.TailnetOn:
		state = tr("已关闭")
	case lapsed && a.tn.wantLogin:
		state = tr("请在浏览器里完成登录…")
	case lapsed:
		state = tr("需要重新登录")
	case a.tn.status.State == tailnet.StateRunning:
		state = fmt.Sprintf(tr("%d 台在线"), len(onlinePeers(a.tn.status)))
	default:
		state = tr("正在连接…")
	}
	if host := tailnetServer(x); host != "" {
		state = host + " · " + state
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("tailnet-acct")).Grow(1).MinWidth(0).MinHeight(52).Padding(8, 16).Gap(12).
			AlignItems(ui.Center).Label(name).FocusRing(false)
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.04))
		}
		b.Children(func() {
			circlePicture(c, 32, a.tailnetPicture(x), name)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, name).FontSize(13).FontWeight(500).SingleLine()
				ui.Text(c, state).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			})
			if !lapsed {
				sf(c, "chevron.right", svgChevronRight, 11).Color(t.TextMuted)
			}
		})
		if b.Clicked() {
			a.prefsSub = "tailnet-account"
		}
		if lapsed {
			ui.Box(c).Padding(0, 16, 0, 0).Shrink(0).Children(func() {
				if macButton(c.Key("tailnet-again"), tr("登录…"), true).Clicked() {
					a.tailnetLogin(c)
				}
			})
		}
	})
}

// accountHeadRow is the first row of an account's page: its picture, with its name and address beside it.
func accountHeadRow(c *ui.Context, picture func(), name, sub string, trailing func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinHeight(64).Padding(10, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		picture()
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(15).FontWeight(600).SingleLine()
			if sub != "" && sub != name {
				ui.Text(c, sub).FontSize(12).TextColor(t.TextMuted).SingleLine()
			}
		})
		if trailing != nil {
			trailing()
		}
	})
}

// renderTailnetAccount is the account's page: who it is, the devices online on it, and signing out.
func (a *App) renderTailnetAccount(c *ui.Context) {
	t := c.Theme()
	x, ok := a.tailnetAccount()
	if !ok { // signed out meanwhile
		a.renderTailnetSummary(c)
		return
	}
	name := tailnetAccountName(x)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		rows := []func(*ui.Context){
			func(c *ui.Context) {
				accountHeadRow(c, func() { circlePicture(c, 48, a.tailnetPicture(x), name) }, name, x.Login, nil)
			},
			func(c *ui.Context) {
				macSettingRow(c, tr("服务器"), firstNonEmpty(x.ControlURL, tr("Tailscale 官方")), nil)
			},
			func(c *ui.Context) {
				a.tailnetSwitchRow(c, tr("启用内置 Tailscale"), tr("关闭后仍保留当前登录状态"))
			},
		}
		prefsRows(c, rows...)
		if x.Name != "" || x.Picture != "" {
			from := "Tailscale"
			if x.ControlURL != "" {
				from = tr("自建服务器")
			}
			ui.Text(c, fmt.Sprintf(tr("头像与昵称同步自 %s，无法在此修改"), from)).
				FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
		}
	})
	if a.settings.TailnetOn && a.tn.status.State == tailnet.StateRunning {
		renderLocalNode(c, a.tn.status, x.ControlURL != "")
	}
	if peers := onlinePeers(a.tn.status); a.settings.TailnetOn && len(peers) > 0 {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			sectionHeader(c, tr("在线的设备"), "")
			renderTailnetPeers(c, peers)
		})
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if dangerRow(c, "tailnet-logout", tr("退出这个账号")) {
			a.tn.askOpen = true
		}
		ui.Text(c, tr("要换一个账号，先退出再登录。")).FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
	})
}

func renderLocalNode(c *ui.Context, st tailnet.Status, selfHosted bool) {
	name := st.NodeName()
	if name == "" && len(st.IPs) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("本机节点"), "")
		groupedCard(c, func() {
			row := func(key, value, label string) {
				ui.Row(c).FillWidth().MinHeight(44).Padding(8, 16).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, value).FontSize(13).Grow(1).MinWidth(0)
					if macButton(c.Key(key), label, false).Clicked() {
						c.WriteClipboard(value)
						c.Toast(tr("已复制") + " " + value)
					}
				})
			}
			if name != "" {
				row("tn-self-name-copy", name, tr("复制名称"))
			}
			if len(st.IPs) > 0 {
				if name != "" {
					macRowDivider(c)
				}
				row("tn-self-ip-copy", st.IPs[0], tr("复制 IP"))
			}
		})
		service := "Tailscale"
		if selfHosted {
			service = "Headscale"
		}
		ui.Text(c, fmt.Sprintf(tr("在 %s 管理后台用名称或 IP 查找本机。"), service)).
			FontSize(12).TextColor(c.Theme().TextMuted).Padding(0, 2)
	})
}

// renderTailnetAdd is signing in on a self-hosted server.
func (a *App) renderTailnetAdd(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		groupedCard(c, func() {
			ui.Row(c).FillWidth().Padding(12).Gap(8).AlignItems(ui.Center).Children(func() {
				in := macField(c, ui.TextInput(c.Key("tailnet-hs"), &a.tn.ctrlDraft).Autocorrect(false).
					Capitalize(ui.CapitalizeNone).Placeholder("https://headscale.example.com").
					Label(tr("服务器地址"))).Height(30).Grow(1)
				addr := tailnet.CleanControlURL(a.tn.ctrlDraft)
				b := macButton(c.Key("tailnet-add-hs"), tr("登录…"), true)
				if addr == "" {
					b.Disabled(true)
				}
				if (b.Clicked() || in.Submitted()) && addr != "" {
					if u, err := url.Parse(addr); err != nil || u.Host == "" {
						c.Toast(tr("服务器地址格式无效，请检查后重试"))
						return
					}
					a.tn.ctrlDraft = ""
					a.prefsSub = a.tailnetPrefsSub()
					a.changeTailnet("add", addr)
				}
			})
		})
		ui.Text(c, tr("请输入 Headscale 控制服务器地址，电脑与移动端需填写同一地址。")).FontSize(12).TextColor(c.Theme().TextMuted).Padding(0, 2)
	})
}

// dangerRow is a card with one red action, as the last thing on a page.
func dangerRow(c *ui.Context, key, label string) (clicked bool) {
	groupedCard(c, func() {
		t := c.Theme()
		b := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(44).Center().Label(label).FocusRing(false)
		if b.Hovered() {
			b.Background(t.Danger.Alpha(0.08))
		}
		b.Children(func() { ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(t.Danger).SingleLine() })
		clicked = b.Clicked()
	})
	return
}
