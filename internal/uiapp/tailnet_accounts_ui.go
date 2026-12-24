package uiapp

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/devname"
	"anyremote/internal/tailnet"
)

// MARK: - Tailscale and Headscale accounts
//
// This computer keeps several sign-ins and uses one at a time, as the phones do (tailnet.Accounts): a
// click goes to another without signing in again, and a Headscale one is added with its address.

// tailnetAddWait is how long a sign-in in the browser may take. This computer can't be reached over
// Tailscale meanwhile, so one given up on goes back to the account used before.
const tailnetAddWait = 10 * time.Minute

// tailnetDo runs a change of accounts. Tests replace it, so that no test starts a real node.
var tailnetDo = func(accts *tailnet.Accounts, op, arg string) error {
	switch op {
	case "add":
		return accts.Add(arg)
	case "cancel":
		return accts.Cancel()
	case "use":
		return accts.Use(arg)
	case "remove":
		return accts.Remove(arg)
	}
	return nil
}

// tailnetAsk is a change that waits for an answer: op "use", "add" or "remove", and what it is for.
type tailnetAsk struct{ op, arg string }

func (a *App) tailnets() *tailnet.Accounts {
	if a.tn.accounts == nil {
		a.tn.accounts = tailnet.OpenAccounts(a.tailnetDir(), tailnet.Hostname(devname.Get()))
	}
	return a.tn.accounts
}

// tailnetAccounts are the accounts signed in to, and the one in use ("" while off or adding one).
func (a *App) tailnetAccounts() (list []tailnet.Account, active string) {
	list, active = a.tailnets().List()
	if len(list) == 0 && a.tailnetSignedIn() {
		// Signed in before there were several: the node hasn't said who yet.
		return []tailnet.Account{{Login: a.tailnetName(), ControlURL: a.settings.TailnetControlURL}}, ""
	}
	if !a.settings.TailnetOn {
		active = ""
	}
	return list, active
}

func tailnetAccountName(x tailnet.Account) string {
	return firstNonEmpty(x.Name, x.Login, x.Tailnet, "Tailscale")
}

// tailnetAccountKind is "Tailscale", or "Headscale · hs.example.com".
func tailnetAccountKind(x tailnet.Account) string {
	if x.ControlURL == "" {
		return "Tailscale"
	}
	if u, err := url.Parse(x.ControlURL); err == nil && u.Host != "" {
		return "Headscale · " + u.Host
	}
	return "Headscale · " + x.ControlURL
}

// askTailnet does op, asking first when devices are connected to this computer: they may be cut off.
// Signing out always asks.
func (a *App) askTailnet(op, arg string) {
	if op == "remove" || a.localHost != nil && len(a.localHost.ActiveClients()) > 0 && a.tailnetSignedIn() {
		a.tn.ask, a.tn.askOpen = tailnetAsk{op, arg}, true
		return
	}
	a.changeTailnet(op, arg)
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
	a.tn.opened = tailnet.Current().AuthURL // of the sign-in before, not the one to open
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
	case "use":
		list, _ := a.tailnets().List()
		for _, x := range list {
			if x.ID == arg { // shown while its node starts
				a.settings.TailnetLogin = firstNonEmpty(x.Login, x.Tailnet)
				a.saveSettings()
			}
		}
	case "remove":
		list, active := a.tailnets().List()
		if arg == active { // the first of the others takes its place
			a.settings.TailnetLogin = ""
			for _, x := range list {
				if x.ID != arg {
					a.settings.TailnetLogin = firstNonEmpty(x.Login, x.Tailnet)
					break
				}
			}
			a.saveSettings()
		}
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

// tailnetSignOut leaves the account in use.
func (a *App) tailnetSignOut() {
	if _, active := a.tailnets().List(); active != "" {
		a.askTailnet("remove", active)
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
	title, note, label := tr("切换 Tailscale 账号？"), tr("正在通过 Tailscale 连着这台电脑的设备会断开。换了账号，只有新账号里的设备能这样连上它。"), tr("切换")
	switch a.tn.ask.op {
	case "remove":
		title, note, label = tr("退出这个 Tailscale 账号？"), tr("这个账号里的设备在外面时，可能就连不上这台电脑了。再用它要重新登录。"), tr("退出")
	case "add":
		title, label = tr("添加 Tailscale 账号？"), tr("继续")
	}
	macDialog(c, &a.tn.askOpen, title, note, func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if macButton(c.Key("tailnet-ask-cancel"), tr("取消"), false).Clicked() {
				a.tn.askOpen = false
			}
			if dangerButton(c, "tailnet-ask-go", label) {
				a.tn.askOpen = false
				if a.tn.ask.op == "remove" && a.prefsSub == "tailnet-account" {
					a.prefsSub = a.tailnetPrefsSub()
				}
				a.changeTailnet(a.tn.ask.op, a.tn.ask.arg)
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
	go func() {
		resp, err := (&http.Client{Timeout: 20 * time.Second}).Get(addr)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
		if err != nil || resp.StatusCode != http.StatusOK {
			return
		}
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

// renderTailnetAccounts lists the accounts: a click uses one, ⓘ opens its page, and 添加账号 adds one.
func (a *App) renderTailnetAccounts(c *ui.Context) {
	t := c.Theme()
	st := a.tn.status
	a.followTailnetLogin(c, st)
	list, active := a.tailnetAccounts()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("Tailscale 和 Headscale"), "")
		var rows []func(*ui.Context)
		for _, x := range list {
			rows = append(rows, func(c *ui.Context) { a.tailnetAccountRow(c, x, x.ID == active) })
		}
		if a.tn.adding {
			rows = append(rows, func(c *ui.Context) {
				sub := tr("请在浏览器里完成登录…")
				if msg := a.tailnetTrouble(); msg != "" {
					sub = msg
				}
				macSettingRow(c, tr("正在添加账号"), sub, func() {
					if macButton(c.Key("tailnet-add-cancel"), tr("取消"), false).Clicked() {
						a.changeTailnet("cancel", "")
					}
				})
			})
		} else {
			rows = append(rows, func(c *ui.Context) {
				label := tr("添加账号")
				if len(list) == 0 {
					label = tr("登录 Tailscale 或 Headscale")
				}
				b := ui.ButtonBase(c.Key("tailnet-add")).FillWidth().MinHeight(44).Padding(8, 12).Gap(12).
					AlignItems(ui.Center).Label(label).FocusRing(false)
				if b.Hovered() {
					b.Background(t.Text.Alpha(0.04))
				}
				b.Children(func() {
					ui.Box(c).Size(32, 20).Center().Shrink(0).Children(func() { sf(c, "plus", svgPlus, 14).Color(macAccent(t)) })
					ui.Text(c, label).FontSize(13).TextColor(macAccent(t)).Grow(1).SingleLine()
				})
				if b.Clicked() {
					a.prefsSub = "tailnet-add"
				}
			})
		}
		prefsRows(c, rows...)
		note := tr("同一个账号里的设备，在外面也能连上这台电脑。")
		if len(list) > 0 {
			note = tr("一次用一个，点一下就切换，不用重新登录。")
		}
		ui.Text(c, note).FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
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

func (a *App) tailnetAccountRow(c *ui.Context, x tailnet.Account, active bool) {
	t := c.Theme()
	name, sub := tailnetAccountName(x), tailnetAccountKind(x)
	if active {
		switch msg := a.tailnetTrouble(); {
		case msg != "":
			sub = msg
		case a.tailnetLapsed():
			sub += " · " + tr("需要重新登录")
			if a.tn.wantLogin {
				sub = tr("请在浏览器里完成登录…")
			}
		case a.tn.status.State == tailnet.StateRunning:
			sub += " · " + fmt.Sprintf(tr("%d 台在线"), len(onlinePeers(a.tn.status)))
		default:
			sub += " · " + tr("正在连接…")
		}
	}
	ui.Row(c.Key("tailnet-acct-" + x.ID)).FillWidth().AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("use")).Grow(1).MinWidth(0).MinHeight(52).Padding(8, 4, 8, 12).Gap(12).
			AlignItems(ui.Center).Label(name).FocusRing(false)
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.04))
		}
		b.Children(func() {
			circlePicture(c, 32, a.tailnetPicture(x), name)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, name).FontSize(13).FontWeight(500).SingleLine()
				ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			})
			if active {
				sf(c, "checkmark", svgCheck, 13).Color(macAccent(t))
			}
		})
		open := func() { a.tn.shown, a.prefsSub = x.ID, "tailnet-account" }
		if b.Clicked() {
			switch {
			case active && a.tailnetLapsed():
				a.tailnetLogin(c)
			case active:
				open()
			default:
				a.askTailnet("use", x.ID)
			}
		}
		info := ui.ButtonBase(c.Key("info")).Size(44, 44).Shrink(0).Center().Label(name + " " + tr("详情")).Tooltip(tr("详情")).FocusRing(false)
		if info.Hovered() {
			info.Background(t.Text.Alpha(0.04))
		}
		info.Children(func() { sf(c, "info.circle", svgInfo, 15).Color(macAccent(t)) })
		if info.Clicked() {
			open()
		}
	})
}

// shownTailnetTitle heads the page of the account opened: "Tailscale 账号" or "Headscale 账号".
func (a *App) shownTailnetTitle() string {
	list, _ := a.tailnetAccounts()
	for _, x := range list {
		if x.ID == a.tn.shown && x.ControlURL != "" {
			return tr("Headscale 账号")
		}
	}
	return tr("Tailscale 账号")
}

// accountHeadRow is the first row of an account's page: its picture, with its name and address beside it.
func accountHeadRow(c *ui.Context, picture func(), name, sub string, trailing func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinHeight(64).Padding(10, 12).Gap(12).AlignItems(ui.Center).Children(func() {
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

// renderTailnetAccount is one account's page: who it is, the devices online on it, and signing out.
func (a *App) renderTailnetAccount(c *ui.Context) {
	t := c.Theme()
	list, active := a.tailnetAccounts()
	var x tailnet.Account
	found := false
	for _, y := range list {
		if y.ID == a.tn.shown {
			x, found = y, true
		}
	}
	if !found { // signed out meanwhile
		a.renderTailnetAccounts(c)
		return
	}
	on := x.ID == active
	name := tailnetAccountName(x)
	rows := []func(*ui.Context){
		func(c *ui.Context) {
			accountHeadRow(c, func() { circlePicture(c, 48, a.tailnetPicture(x), name) }, name, x.Login, nil)
		},
		func(c *ui.Context) {
			macSettingRow(c, tr("服务器"), firstNonEmpty(x.ControlURL, tr("Tailscale 官方")), nil)
		},
	}
	if on {
		rows = append(rows, func(c *ui.Context) {
			a.tailnetSwitchRow(c, tr("使用 Tailscale"), tr("关掉后仍然保持登录"))
		})
	} else {
		rows = append(rows, func(c *ui.Context) {
			macSettingRow(c, tr("没在用"), tr("已经登录过，切换过来不用重新登录"), func() {
				if macButton(c.Key("tailnet-use"), tr("切换到它"), true).Clicked() {
					a.askTailnet("use", x.ID)
				}
			})
		})
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		prefsRows(c, rows...)
		if x.Name != "" || x.Picture != "" {
			ui.Text(c, fmt.Sprintf(tr("头像和昵称来自 %s，在这里不能改"), strings.Split(tailnetAccountKind(x), " ")[0])).
				FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
		}
	})
	if peers := onlinePeers(a.tn.status); on && len(peers) > 0 {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			sectionHeader(c, tr("在线的设备"), "")
			renderTailnetPeers(c, peers)
		})
	}
	if dangerRow(c, "tailnet-logout", tr("退出这个账号")) {
		if x.ID == "" {
			a.tailnetSignOut()
			a.prefsSub = a.tailnetPrefsSub()
			return
		}
		a.askTailnet("remove", x.ID)
	}
}

// renderTailnetAdd is adding an account: Tailscale's own sign-in, or a Headscale server's.
func (a *App) renderTailnetAdd(c *ui.Context) {
	add := func(addr string) {
		a.prefsSub = a.tailnetPrefsSub()
		a.askTailnet("add", addr)
	}
	prefsRows(c, func(c *ui.Context) {
		macSettingRow(c, "Tailscale", tr("用 Google、GitHub、Apple 等登录"), func() {
			if macButton(c.Key("tailnet-add-ts"), tr("登录…"), true).Clicked() {
				add("")
			}
		})
	})
	prefsSection(c, tr("或者用自己的 Headscale"), func() {
		groupedCard(c, func() {
			ui.Row(c).FillWidth().Padding(12).Gap(8).AlignItems(ui.Center).Children(func() {
				in := macField(c, ui.TextInput(c.Key("tailnet-hs"), &a.tn.ctrlDraft).Autocorrect(false).
					Capitalize(ui.CapitalizeNone).Placeholder("https://headscale.example.com").
					Label(tr("服务器地址"))).Height(30).Grow(1)
				addr := tailnet.CleanControlURL(a.tn.ctrlDraft)
				b := macButton(c.Key("tailnet-add-hs"), tr("登录…"), false)
				if addr == "" {
					b.Disabled(true)
				}
				if (b.Clicked() || in.Submitted()) && addr != "" {
					if u, err := url.Parse(addr); err != nil || u.Host == "" {
						c.Toast(tr("这个地址不对，再看一下"))
						return
					}
					a.tn.ctrlDraft = ""
					add(addr)
				}
			})
		})
		ui.Text(c, tr("手机和电脑要填同一个。")).FontSize(12).TextColor(c.Theme().TextMuted).Padding(0, 2)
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
