package uiapp

import (
	"fmt"
	"net"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/tailnet"
)

// tailnetUI is what the Tailscale settings section and the computers list's login card keep between frames.
type tailnetUI struct {
	status          tailnet.Status
	unwatch         func()
	wantLogin       bool   // 登录 was pressed: open the sign-in page once it comes
	opened          string // the sign-in page already opened
	remindAnyRemote bool   // Tailscale just finished signing in: offer AnyRemote account for auth-free connections
	remindDismissed bool
	ctrlDraft       string // the Headscale address being typed
	err             string

	accounts *tailnet.Accounts // the sign-ins kept here (tailnet_accounts_ui.go)
	adding   bool              // one is being signed in to
	addSeq   int
	askOpen  bool                  // whether to sign out
	pictures map[string]*ui.Bitmap // by address; nil while on its way
}

// tailnetAutoStart: New brings the node up when the settings say so (they do by default). Tests turn
// it off, so that no test starts a real Tailscale node.
var tailnetAutoStart = true

func (a *App) tailnetDir() string {
	dir := a.configDir
	if dir == "" {
		dir = auth.DefaultConfigDir()
	}
	return filepath.Join(dir, "tailnet")
}

// startTailnet runs the app's own Tailscale node with the saved settings. The computer side serves on
// it too (host.Server registers with tailnet.Serve), so devices on the tailnet reach this Mac.
func (a *App) startTailnet() {
	a.watchTailnet()
	accts, first := a.tailnets(), a.settings.TailnetControlURL
	back := ""
	if list, active := accts.List(); active == "" && len(list) > 0 {
		// The app quit while another account was being added: back to the one before.
		back = list[0].ID
		for _, x := range list {
			if x.Login != "" && x.Login == a.settings.TailnetLogin {
				back = x.ID
			}
		}
	}
	go func() {
		var err error
		if back != "" {
			err = accts.Use(back)
		} else {
			err = accts.Start(first)
		}
		a.runUI(func() {
			a.tn.err = ""
			if err != nil {
				a.tn.err = err.Error()
			}
		})
	}()
}

// watchTailnet follows the node: its status, and who is signed in.
func (a *App) watchTailnet() {
	if a.tn.unwatch != nil {
		return
	}
	accts := a.tailnets()
	a.tn.unwatch = tailnet.Watch(func(st tailnet.Status) {
		news := accts.Note(st)
		a.runUI(func() {
			a.noteTailnetStatus(st, news)
		})
	})
}

// renderTailnetSection is the narrow layout's Tailscale page: the switch, the account and the devices
// online.
func (a *App) renderTailnetSection(c *ui.Context) {
	st := a.tn.status
	a.followTailnetLogin(c, st)
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, "Tailscale", "")
		groupedCard(c, func() {
			a.tailnetSwitchRow(c, tr("内置 Tailscale"), tr("在外面也能连上这台电脑"))
		})
		ui.Box(c).Height(8)
		a.renderTailnetSummary(c)
		if peers := onlinePeers(st); a.settings.TailnetOn && len(peers) > 0 {
			ui.Column(c).FillWidth().Gap(8).Padding(16, 0, 0, 0).Children(func() {
				sectionHeader(c, tr("在线设备"), fmt.Sprint(len(peers)))
				renderTailnetPeers(c, peers)
			})
		}
	})
	// The AnyRemote account is another one, and not needed beside Tailscale: by its own name here, so
	// that nothing asks someone signed in to sign in.
	if a.tailnetSignedIn() && !a.signedIn() {
		groupedCard(c, func() {
			macSettingRow(c, tr("AnyRemote 账号（可选）"), tr("登录后，同一账号的设备会自动出现"), func() {
				if macButton(c.Key("tailnet-anyremote"), tr("登录…"), false).Clicked() {
					a.openSignIn()
				}
			})
		})
	}
}

func (a *App) tailnetSwitchRow(c *ui.Context, title, sub string) {
	macSettingRow(c, title, sub, func() {
		on := a.settings.TailnetOn
		if macSwitch(c.Key("tailnet-sw"), &on).Label(title).Changed() {
			a.settings.TailnetOn = on
			a.saveSettings()
			if on {
				a.startTailnet()
			} else {
				accts, adding := a.tailnets(), a.tn.adding
				a.tn.wantLogin, a.tn.adding = false, false
				go func() {
					if adding {
						_ = tailnetDo(accts, "cancel", "")
					}
					tailnet.Stop()
				}()
			}
		}
	})
}

// onlinePeers are the devices online on the tailnet.
func onlinePeers(st tailnet.Status) []tailnet.Peer {
	if st.State != tailnet.StateRunning {
		return nil
	}
	var peers []tailnet.Peer
	for _, p := range st.Peers {
		if p.Online && len(p.IPs) > 0 {
			peers = append(peers, p)
		}
	}
	return peers
}

// renderTailnetPeers lists them: the name and its Tailscale address, and on the right whether the way
// there is direct or through a Tailscale relay.
func renderTailnetPeers(c *ui.Context, peers []tailnet.Peer) {
	t := c.Theme()
	groupedCard(c, func() {
		for i, p := range peers {
			if i > 0 {
				macRowDivider(c)
			}
			ui.Row(c).FillWidth().MinHeight(40).Padding(6, 16).Gap(10).AlignItems(ui.Center).Children(func() {
				sf(c, "laptopcomputer", svgLaptop, 15).Color(t.TextMuted)
				ui.Text(c, p.Name).FontSize(13).SingleLine().Shrink(1).MinWidth(0)
				ui.Spacer(c)
				ui.Text(c, p.IPs[0]).FontSize(12).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				way, col := tr("在线"), t.TextMuted
				switch p.Path {
				case "direct":
					way, col = tr("直连"), t.Success
				case "derp":
					way, col = tr("中继"), t.Warning
				}
				ui.Box(c).Padding(2, 8).Radius(999).Background(col.Alpha(0.14)).Shrink(0).Children(func() {
					ui.Text(c, way).FontSize(11).FontWeight(500).TextColor(col).SingleLine()
				})
			})
		}
	})
}

// noteTailnetStatus records the latest Tailscale status and, once a Tailscale sign-in completes,
// offers to sign in to AnyRemote so devices on the same account connect without auth prompts.
func (a *App) noteTailnetStatus(st tailnet.Status, added bool) {
	a.tn.status = st
	completed := false
	if added { // the account being added is signed in
		completed = a.tn.wantLogin || a.tn.adding
		a.tn.adding, a.tn.wantLogin = false, false
	} else if a.tn.wantLogin && st.State == tailnet.StateRunning && !a.tn.adding {
		completed = true
		a.tn.wantLogin = false
	}
	if completed && !a.signedIn() && !a.tn.remindDismissed {
		a.tn.remindAnyRemote = true
	}
}

// followTailnetLogin opens the sign-in page once Tailscale (or Headscale) hands one out after 登录.
func (a *App) followTailnetLogin(c *ui.Context, st tailnet.Status) {
	if a.tn.wantLogin && st.AuthURL != "" && st.AuthURL != a.tn.opened {
		a.tn.opened = st.AuthURL
		c.OpenURL(st.AuthURL)
	}
	if a.tn.wantLogin && st.State == tailnet.StateRunning && !a.tn.adding { // adding: still the account before
		a.tn.wantLogin = false
		if !a.signedIn() && !a.tn.remindDismissed {
			a.tn.remindAnyRemote = true
		}
	}
}

// renderTailnetAnyRemoteRemindDialog reminds the user to also sign in to AnyRemote right after
// signing in to Tailscale, so devices on the same account connect automatically without auth prompts.
func (a *App) renderTailnetAnyRemoteRemindDialog(c *ui.Context) {
	open := a.tn.remindAnyRemote
	macDialog(c, &open, tr("Tailscale 已登录，顺便登录 AnyRemote 吗？"),
		tr("登录同一个 AnyRemote 账号后，你的电脑和手机会自动互信，连接时免认证、无需配对。"), func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("tailnet-remind-later"), tr("暂不"), false).Clicked() {
					a.tn.remindAnyRemote = false
					a.tn.remindDismissed = true
				}
				if macButton(c.Key("tailnet-remind-signin"), tr("登录 AnyRemote"), true).Clicked() {
					a.tn.remindAnyRemote = false
					a.tn.remindDismissed = true
					a.openSignIn()
				}
			})
		})
	if !open && a.tn.remindAnyRemote {
		a.tn.remindAnyRemote = false
		a.tn.remindDismissed = true
	}
}

// tailnetLogin turns the built-in node on if it is off and opens the Tailscale sign-in page, now if
// there is one already, else as soon as the node hands one out.
func (a *App) tailnetLogin(c *ui.Context) {
	if !a.settings.TailnetOn {
		a.settings.TailnetOn = true
		a.saveSettings()
		a.startTailnet()
	}
	a.tn.wantLogin, a.tn.opened = true, ""
	if st := tailnet.Current(); st.AuthURL != "" {
		a.tn.opened = st.AuthURL
		c.OpenURL(st.AuthURL)
	}
}

// renderTailnetLoginCard heads the computers list while this device is on neither account: its 登录…
// opens the sign-in page, where Tailscale is one of the ways. Computers and phones on the same
// AnyRemote or Tailscale account then show up in the list by themselves.
func (a *App) renderTailnetLoginCard(c *ui.Context) {
	st := tailnet.Current()
	a.followTailnetLogin(c, st)
	// tailnetSignedIn, not the node's state: while the node starts, a login it remembers counts, so
	// the card doesn't flash at every launch.
	if a.tailnetSignedIn() || a.signedIn() {
		return
	}
	t := c.Theme()
	groupedCard(c, func() {
		ui.Row(c).FillWidth().Padding(macOr(12, 16)).Gap(12).AlignItems(ui.Center).Children(func() {
			sf(c, "person.crop.circle", svgUser, macOr(20, 24)).Color(t.Accent)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, tr("登录")).FontSize(macOr(13, 16)).FontWeight(600)
				sub := tr("同一账号的电脑和手机会自动出现")
				if a.tn.wantLogin {
					sub = tr("请在浏览器里完成登录…")
				} else if st.State == tailnet.StateError && st.Error != "" {
					sub = st.Error
				}
				ui.Text(c, sub).FontSize(macOr(11.5, 12.5)).TextColor(t.TextMuted)
			})
			if macStyle {
				if macButton(c.Key("tailnet-card-login"), tr("登录…"), true).Clicked() {
					a.openSignIn()
				}
			} else if pillButton(c.Key("tailnet-card-login"), tr("登录"), true, 32).Clicked() {
				a.openSignIn()
			}
		})
	})
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// tailnetRouteLabel names the way the open connection goes when it is through the app's own
// Tailscale node: "Tailscale 直连" or "经 Tailscale 中继"; "" when it isn't.
func (a *App) tailnetRouteLabel() string {
	if a.conn == nil || a.conn.Route() != "tailnet" {
		return ""
	}
	host, _, err := net.SplitHostPort(a.conn.Endpoint())
	if err != nil {
		return "Tailscale"
	}
	switch path, addr := tailnet.PeerPath(host); path {
	case "direct":
		return tr("Tailscale 直连") + " · " + addr
	case "derp":
		if a.rtcConnected && !a.settings.ForceTCP {
			return tr("直连")
		}
		return tr("经 Tailscale 中继") + " · " + addr
	}
	if a.rtcConnected && !a.settings.ForceTCP {
		return tr("直连")
	}
	return "Tailscale"
}

// tailnetSignedIn: the built-in node is on the tailnet, or is starting with an account it was signed in
// to before, so the app doesn't look signed out for the seconds it takes to start.
func (a *App) tailnetSignedIn() bool {
	st := tailnet.Current()
	if st.State == tailnet.StateRunning {
		if l := tailnet.Login(); l != "" && l != a.settings.TailnetLogin {
			a.settings.TailnetLogin = l
			a.saveSettings()
		}
		return true
	}
	if a.settings.TailnetLogin == "" || !a.settings.TailnetOn {
		return false
	}
	switch st.State {
	case tailnet.StateStarting, tailnet.StateOff, "":
		return true
	case tailnet.StateNeedsLogin:
		if a.tn.adding { // still signed in to the one before
			return true
		}
		a.settings.TailnetLogin = "" // signed out on Tailscale's side: show 登录 from now on
		a.saveSettings()
	}
	return false
}

// tailnetName is the Tailscale account's name: the node's, else the one remembered.
func (a *App) tailnetName() string {
	return firstNonEmpty(tailnet.Login(), a.settings.TailnetLogin)
}

// tailscaleAddr: ep is a Tailscale address (100.64.0.0/10), as one the system's Tailscale app reaches.
func tailscaleAddr(ep string) bool {
	if i := strings.Index(ep, "://"); i >= 0 {
		ep = ep[i+3:]
	}
	if i := strings.IndexByte(ep, '/'); i >= 0 {
		ep = ep[:i]
	}
	host := ep
	if h, _, err := net.SplitHostPort(ep); err == nil {
		host = h
	}
	ip := net.ParseIP(host).To4()
	return ip != nil && ip[0] == 100 && ip[1] >= 64 && ip[1] <= 127
}
