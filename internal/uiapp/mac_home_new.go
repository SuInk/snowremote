package uiapp

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - 新建窗口 and 新建终端
//
// Two buttons under a computer's screen on its 主页. A window is chosen by its app, of all the computer
// has, and opens here once the computer shows it. Not connected yet, both connect first.

type homeNew int

const (
	newNothing homeNew = iota
	newWindow
	newTerm
)

const (
	launchLooks = 1500 * time.Millisecond // how often a started app's window is looked for
	launchWait  = 20 * time.Second        // how long
	launchFresh = 3 * time.Second         // a running app may only come to the front: its window will do then
)

type newState struct {
	want     homeNew // once connected
	wantHost string

	open  bool // the list of apps
	query string
	host  string // whose apps these are
	apps  []protocol.InstalledApp
	icons map[string]*ui.Bitmap

	starting *startedApp
}

// startedApp is one whose window is waited for.
type startedApp struct {
	id, name string
	had      map[uint32]bool // the windows from before
	at       time.Time
}

// canNewWindow is whether windows can be opened there by app: not known before connecting, but on
// servers there are none.
func (a *App) canNewWindow(d sideDevice) bool {
	if d.pc.server {
		return false
	}
	return a.conn == nil || !a.sideConnected(d.pc) || a.snapshot.Host.AppList
}

func (a *App) renderHomeNew(c *ui.Context, d sideDevice, w float32) {
	ui.Row(c.Key("home-new")).Width(w).Gap(homeGap).Children(func() {
		if a.canNewWindow(d) && homeNewButton(c, "home-new-window", "macwindow.badge.plus", svgWindow, tr("新建窗口")).Clicked() {
			a.startNew(d, newWindow)
		}
		if homeNewButton(c, "home-new-term", "apple.terminal", svgTerminal, tr("新建终端")).Clicked() {
			a.startNew(d, newTerm)
		}
	})
}

func homeNewButton(c *ui.Context, key, sym string, svg *ui.SVG, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Height(44).Radius(12).Gap(9).Center().Label(label).FocusRing(false).
		Background(glassFill(t)).Border(0.5, t.Text.Alpha(0.12)).TextColor(t.Text)
	if b.Hovered() {
		b.Background(t.Text.Alpha(0.13)).Border(0.5, t.Text.Alpha(0.26))
	}
	b.AnimatePose(liftPose(b, 1, 0.98), ui.Snappy)
	b.Children(func() {
		sf(c, sym, svg, 15).Color(t.Text.Alpha(0.85))
		ui.Text(c, label).FontSize(13).FontWeight(500).SingleLine()
	})
	return b
}

func (a *App) startNew(d sideDevice, what homeNew) {
	if a.conn != nil && a.sideConnected(d.pc) {
		a.openNew(what)
		return
	}
	a.newUI.want, a.newUI.wantHost = what, d.pc.id
	if a.connecting && a.desiredEndpoint == d.pc.ep {
		return
	}
	page := navDevices
	if what == newTerm {
		page = navTerminals
	}
	a.openDevicePage(d, page)
}

// openWantedNew does what waited for the connection.
func (a *App) openWantedNew(s protocol.StateSnapshot) {
	what := a.newUI.want
	a.newUI.want = newNothing
	if what != newNothing && a.newUI.wantHost == s.Host.HostID {
		a.openNew(what)
	}
}

func (a *App) openNew(what homeNew) {
	switch {
	case a.conn == nil:
	case what == newTerm:
		a.createAndOpenTerm("shell", tr("终端"))
	case what == newWindow && a.snapshot.Host.AppList:
		if host := a.snapshot.Host.HostID; a.newUI.host != host {
			a.newUI.host, a.newUI.apps, a.newUI.icons = host, nil, nil
		}
		a.newUI.open, a.newUI.query = true, ""
		_ = a.conn.ListApps()
	}
}

func (a *App) onAppList(host string, l protocol.AppList) {
	if a.newUI.host != host {
		return
	}
	a.newUI.apps = l.Apps
	var ids []string
	for _, app := range l.Apps {
		if _, ok := a.newUI.icons[app.ID]; !ok {
			ids = append(ids, app.ID)
		}
	}
	for len(ids) > 0 && a.conn != nil { // the computer answers for 200 at a time
		n := min(len(ids), 200)
		_ = a.conn.GetAppIcons(ids[:n], 64)
		ids = ids[n:]
	}
}

func (a *App) onListIcon(host string, ic protocol.AppIcon) {
	if a.newUI.host != host || len(ic.PNG) == 0 {
		return
	}
	bmp, err := ui.DecodeBitmap(ic.PNG)
	if err != nil {
		return
	}
	if a.newUI.icons == nil {
		a.newUI.icons = map[string]*ui.Bitmap{}
	}
	a.newUI.icons[ic.AppID] = bmp
}

// windowsOfApp is what the computer shows of an app.
func windowsOfApp(s protocol.StateSnapshot, id string) []protocol.WindowInfo {
	for _, app := range s.Apps {
		if app.ID == id {
			return app.Windows
		}
	}
	return nil
}

// startApp has the computer open the app, and waits for its window.
func (a *App) startApp(app protocol.InstalledApp) {
	a.newUI.open = false
	if a.conn == nil {
		return
	}
	st := &startedApp{id: app.ID, name: app.Name, had: map[uint32]bool{}, at: time.Now()}
	for _, w := range windowsOfApp(a.snapshot, app.ID) {
		st.had[w.WindowID] = true
	}
	a.newUI.starting = st
	conn := a.conn
	go func() {
		_ = conn.LaunchApp(app.ID, "")
		for time.Since(st.at) < launchWait {
			time.Sleep(launchLooks)
			waiting := make(chan bool, 1)
			a.runUI(func() { waiting <- a.newUI.starting == st && a.conn == conn })
			select {
			case w := <-waiting:
				if !w {
					return
				}
			case <-time.After(launchWait): // the app is closing
				return
			}
			_ = conn.RefreshState()
		}
		a.runUI(func() {
			if a.newUI.starting == st {
				a.newUI.starting = nil
				a.errorBanner = fmt.Sprintf(tr("「%s」未打开任何窗口"), st.name)
			}
		})
	}()
}

// openStarted opens the window of an app started here, once the computer shows it.
func (a *App) openStarted(s protocol.StateSnapshot) {
	st := a.newUI.starting
	if st == nil {
		return
	}
	var old *protocol.WindowInfo
	for _, w := range windowsOfApp(s, st.id) {
		if w.Minimized {
			continue
		}
		if !st.had[w.WindowID] {
			a.newUI.starting = nil
			a.openWindowStream(w)
			return
		}
		if old == nil || w.Focused {
			old = &w
		}
	}
	if old != nil && time.Since(st.at) > launchFresh {
		a.newUI.starting = nil
		a.openWindowStream(*old)
	}
}

// renderNewWindowSheet is the list of apps to open a window of.
func (a *App) renderNewWindowSheet(c *ui.Context) {
	st := &a.newUI
	if a.conn == nil {
		st.open = false
		return
	}
	q := strings.ToLower(strings.TrimSpace(st.query))
	var list []protocol.InstalledApp
	for _, app := range st.apps {
		if q == "" || strings.Contains(strings.ToLower(app.Name), q) {
			list = append(list, app)
		}
	}
	macSheet(c, &st.open, 400, func() {
		t := c.Theme()
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("新建窗口")).FontSize(15).FontWeight(600).Grow(1)
			if barIcon(c, "new-close", "xmark", svgClose, tr("关闭"), false).Clicked() {
				st.open = false
			}
		})
		in := ui.SearchField(c.Key("new-search"), &st.query).Placeholder(tr("搜索应用")).Label(tr("搜索应用")).FillWidth().Height(32)
		in.AutoFocus()
		in.OnShortcut(0, ui.KeyEnter, func() {
			if len(list) > 0 {
				a.startApp(list[0])
			}
		})
		ui.Scroll(c.Key("new-apps")).FillWidth().Height(340).Children(func() {
			switch {
			case st.apps == nil:
				ui.Column(c).FillWidth().Height(340).Center().Children(func() { ui.Spinner(c) })
				return
			case len(list) == 0:
				ui.Column(c).FillWidth().Height(340).Center().Children(func() {
					ui.Text(c, tr("没有找到应用")).FontSize(13).TextColor(t.TextMuted)
				})
				return
			}
			ui.Column(c).FillWidth().Children(func() {
				for i, app := range list {
					b := ui.ButtonBase(c.Key("new-app-"+app.ID)).FillWidth().Height(38).Padding(0, 8).Radius(8).Gap(10).AlignItems(ui.Center).
						Label(app.Name).FocusRing(false).TextColor(t.Text)
					if b.Hovered() || q != "" && i == 0 { // the one Return opens
						b.Background(t.Text.Alpha(0.09))
					}
					b.Children(func() {
						if bmp := st.icons[app.ID]; bmp != nil {
							ui.Image(c, bmp).Size(24, 24).Shrink(0)
						} else {
							a.renderAppIcon(c, protocol.AppEntry{Name: app.Name}, 24)
						}
						ui.Text(c, app.Name).FontSize(13).SingleLine().Grow(1).MinWidth(0)
						if len(windowsOfApp(a.snapshot, app.ID)) > 0 {
							ui.Text(c, tr("已打开")).FontSize(12).TextColor(t.TextMuted).Shrink(0)
						}
					})
					if b.Clicked() {
						a.startApp(app)
					}
				}
			})
		})
	})
}
