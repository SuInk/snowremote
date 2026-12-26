package uiapp

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"

	"anyremote/internal/protocol"
)

// MARK: - A computer's 主页
//
// Its screen in its own shape, its windows and terminals under it, and the conversation with it down the right side:
// behind a tab, few find that they can talk to a computer. All of it is on the computer's own desktop
// picture, washed out, so the screen doesn't stand out as a picture glued to a gray page.

const (
	homePad       = 20
	homeGap       = 14
	homeChatMin   = 240
	homePicRadius = 9 // more would cut into what is in a screen's corners
	homeChatMost  = 420
	homeSwitch    = 220 * time.Millisecond // from one computer's to another's
)

// homeFrame is how a computer's 主页 is laid out.
type homeFrame struct {
	picW, picH float32
	chatW      float32 // 0: no room for the conversation, which then has its tab only
	room       float32 // the page's height, inside its margins
}

// homeFrameOf fits a screen of that shape. It is never drawn in another: where it would get too small
// for what stands on it, the conversation makes way.
func (a *App) homeFrameOf(c *ui.Context, aspect float32) homeFrame {
	_, winH := c.Size()
	wide := a.mainWidth(c) - 2*homePad
	f := homeFrame{room: max(260, winH-pageBarH-2*homePad)}
	if a.mainWidth(c) < barTabsMinW { // the tabs have a row of their own
		f.room = max(260, f.room-42)
	}
	left := wide
	if chat := min(max(wide*0.3, homeChatMin), 340); (wide-chat-homeGap)/aspect >= previewMinH && f.room >= 340 {
		f.chatW, left = chat, wide-chat-homeGap
	}
	f.picW, f.picH = left, left/aspect
	most := f.room
	if f.chatW > 0 { // some of its windows show under it
		most = max(previewMinH, f.room-190)
	}
	if f.picH > most {
		f.picW, f.picH = most*aspect, most
	}
	if f.chatW > 0 {
		f.chatW = min(homeChatMost, wide-homeGap-f.picW)
	}
	f.picH = max(f.picH, previewMinH)
	return f
}

// renderHome lays a 主页 out: main under each other on the left, the conversation on the right.
func (a *App) renderHome(c *ui.Context, d sideDevice, f homeFrame, main func()) {
	a.homeChat = f.chatW > 0
	// Another computer's comes in softly: the picture behind changes with it (renderAmbient).
	ui.Row(c.Key("home-"+homeID(d))).Transition(shownMotion(c, ui.ElementTransition{Duration: homeSwitch, Colors: true, Enter: &ui.Motion{Y: 10}})).Grow(1).Basis(0).MinHeight(0).FillWidth().Padding(homePad, homePad, 0, homePad).Gap(homeGap).Justify(ui.Center).Children(func() {
		left := ui.Scroll(c.Key("home-main")).FillHeight()
		if f.chatW > 0 {
			left.Width(f.picW).Shrink(0)
		} else {
			left.Grow(1).Basis(0).MinWidth(0)
		}
		left.Children(func() {
			ui.Column(c).FillWidth().Gap(homeGap).AlignItems(ui.Center).Padding(0, 0, homePad, 0).Children(main)
		})
		if f.chatW > 0 {
			ui.Column(c.Key("home-side")).Width(f.chatW).Shrink(0).FillHeight().Padding(0, 0, homePad, 0).Children(func() { a.renderHomeChat(c, d, f.chatW) })
		}
	})
}

// shownMotion is t while the window shows. Behind others nothing moves until it does, and what was
// coming in would stay unseen in the window's picture (Mission Control, a phone looking at this Mac).
func shownMotion(c *ui.Context, t ui.ElementTransition) ui.ElementTransition {
	if c.WindowHidden() {
		t.Duration, t.Animation, t.ExitDuration = -1, nil, 0
	}
	return t
}

// homeChatTo is the conversation with the computer of a 主页, connected or not.
func (a *App) homeChatTo(d sideDevice, w float32) chatTo {
	to := chatTo{panel: w}
	switch {
	case d.kind == devOffline:
		to.id = d.offline.DeviceID
	case a.conn != nil && a.sideConnected(d.pc):
		to.id = a.chatHost()
	default:
		to.id = d.pc.id
		to.reach = func() {
			if a.conn != nil && a.sideConnected(d.pc) || a.connecting && a.desiredEndpoint == d.pc.ep {
				return
			}
			a.wantDesktop = false
			a.page = navDevices
			a.openComputer(d.pc, true)
		}
	}
	to.ids = []string{to.id}
	return to
}

func (a *App) renderHomeChat(c *ui.Context, d sideDevice, w float32) {
	t := c.Theme()
	to := a.homeChatTo(d, w)
	if !a.chatAway(to) {
		a.chatUnread = 0
		a.askChatClipboard()
	}
	ui.Column(c.Key("home-chat")).FillWidth().Grow(1).Basis(0).MinHeight(0).Radius(16).Clip().
		Background(glassFill(t)).Border(0.5, t.Text.Alpha(0.14)).Children(func() {
		ui.Row(c).FillWidth().Height(40).Padding(0, 6, 0, 14).Shrink(0).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("会话")).FontSize(13).FontWeight(600).Grow(1).SingleLine()
			if barIcon(c, "home-chat-open", "arrow.up.left.and.arrow.down.right", svgExpand, tr("打开会话"), false).Clicked() {
				a.openTab(d, navChat)
			}
		})
		a.renderChat(c, to)
	})
}

// glassFill is a panel's over the computer's washed-out desktop picture.
func glassFill(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.07)
	}
	return ui.RGBA(255, 255, 255, 0.6)
}

// MARK: Windows and terminals under the picture

// homeTile is one of the windows and terminals shown there.
type homeTile struct {
	key, title, app string
	still           *ui.Bitmap
	term            bool
	text            string // what the terminal last showed here
	end             func()
	menu            func(m *ui.Menu)
	open            func()
}

// homeWindowTiles is a computer's windows: those open while it is connected, else those it had. A locked
// computer shows none.
func (a *App) homeWindowTiles(c *ui.Context, d sideDevice) []homeTile {
	if d.kind == devPC && (d.pc.server || a.isDeviceLocked(d)) {
		return nil
	}
	var out []homeTile
	if d.kind == devPC && a.conn != nil && a.sideConnected(d.pc) {
		a.maybeRequestThumbnails()
		hc := homeComputer{id: a.snapshot.Host.HostID, name: a.hostDisplayName(), main: true, snap: a.snapshot}
		wins := homeWindows(hc, "", a.onHome)
		wins = append(wins, homeWindows(hc, "", func(app protocol.AppEntry) bool { return !a.onHome(app) })...)
		for _, it := range wins {
			win, app := *it.win, it.app
			if win.Minimized {
				continue
			}
			tile := homeTile{
				key: fmt.Sprint(win.WindowID), title: firstNonEmpty(cleanWindowTitle(win.Title), app.Name), app: app.Name, still: a.thumbs[win.WindowID],
				menu: func(m *ui.Menu) { a.buildHomeTileMenu(m, hc, app, win) },
				open: func() { a.openHomeWindow(hc, win, false) },
			}
			if s := a.windowShown(win); s != aiNone {
				tile.end = func() { aiBadge(c, s) }
			}
			out = append(out, tile)
		}
		return out
	}
	kept := a.windowsOf(homeID(d))
	if kept == nil {
		return nil
	}
	for i := range kept.Windows {
		w := &kept.Windows[i]
		out = append(out, homeTile{
			key: fmt.Sprint(w.ID), title: firstNonEmpty(w.Title, w.App), app: w.App, still: w.still(),
			open: func() {
				if d.kind == devOffline {
					a.wakeFor(d, wakeWish{page: navWindows, window: w.ID})
					return
				}
				a.wantDesktop = false
				a.openComputer(d.pc, true)
				a.autoOpenWinID = w.ID
				a.page = navWindows
			},
		})
	}
	return out
}

func homeID(d sideDevice) string {
	if d.kind == devOffline {
		return d.offline.DeviceID
	}
	return d.pc.id
}

// homeTermTiles is its terminals, the newest first: those running while it is connected, else those that
// were.
func (a *App) homeTermTiles(c *ui.Context, d sideDevice) []homeTile {
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	id := homeID(d)
	list := a.settings.LastTerminals[id]
	if connected {
		id = firstNonEmpty(a.snapshot.Host.HostID, id)
		list = savedTerminals(a.snapshot.Sessions)
	}
	texts := a.termTextsOf(id)
	var out []homeTile
	for _, s := range slices.Backward(list) {
		tile := homeTile{key: "term-" + s.ID, title: s.Name, app: tr("终端"), term: true, text: texts[s.ID].Text}
		switch {
		case connected:
			tile.open = func() {
				a.openTab(d, navTerminals)
				a.attachRemoteTerm(s.ID, s.Name)
			}
			for _, t := range a.snapshot.Sessions {
				if t.SessionID != s.ID {
					continue
				}
				if st := a.termShown(t); st != aiNone {
					tile.end = func() { aiBadge(c, st) }
				}
			}
		case d.kind == devOffline: // its text can be read meanwhile
			tile.open = func() {
				a.awayTerm = s.ID
				a.openTab(d, navTerminals)
			}
		default:
			tile.open = func() {
				a.deviceSel, a.page = d.key, navTerminals
				a.openSavedTerm(d.pc, s)
			}
		}
		out = append(out, tile)
	}
	return out
}

// homeShare is how many windows and terminals show where slots tiles fit: windows first, but not so that
// none of the terminals shows.
func homeShare(wins, terms, slots int) (w, t int) {
	if wins+terms <= slots {
		return wins, terms
	}
	t = min(terms, max(1, slots/4))
	w = min(wins, slots-t)
	return w, min(terms, slots-w)
}

// renderHomeTiles shows as many of the windows and terminals as fit under the picture, room high.
func (a *App) renderHomeTiles(c *ui.Context, d sideDevice, w, room float32) {
	wins, terms := a.homeWindowTiles(c, d), a.homeTermTiles(c, d)
	n := len(wins) + len(terms)
	if n == 0 {
		return
	}
	const head, name, least = 20, 24, 84
	cols := min(max(int(w/190), 2), 4)
	cols = min(cols, n) // a few take the whole width
	rows := 1
	if n > cols && (room-head-2*homeGap)/2-name >= least {
		rows = 2
	}
	nw, nt := homeShare(len(wins), len(terms), rows*cols)
	tiles := append(wins[:nw:nw], terms[:nt]...)
	tileW := (w - float32(cols-1)*homeGap) / float32(cols)
	stillH := min(max((room-head-float32(rows)*homeGap)/float32(rows)-name, least), tileW*0.66)
	ui.Column(c.Key("home-tiles")).Width(w).Gap(10).Padding(4, 0, 0, 0).Children(func() {
		title := tr("开着的")
		if d.kind == devOffline || a.conn == nil || !a.sideConnected(d.pc) {
			title = tr("上次开着")
		}
		ui.Row(c).FillWidth().Height(head).Gap(14).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
			if len(wins) > 0 && homeAll(c, "home-all-wins", fmt.Sprintf(tr("窗口 %d"), len(wins))) {
				a.openTab(d, navWindows)
			}
			if len(terms) > 0 && homeAll(c, "home-all-terms", fmt.Sprintf(tr("终端 %d"), len(terms))) {
				a.openTab(d, navTerminals)
			}
		})
		for r := 0; r < rows; r++ {
			ui.Row(c).FillWidth().Gap(homeGap).AlignItems(ui.Start).Children(func() {
				for i := r * cols; i < min(len(tiles), (r+1)*cols); i++ {
					renderHomeTile(c, tiles[i], tileW, stillH)
				}
			})
		}
	})
}

// homeAll leads to the page with all of them.
func homeAll(c *ui.Context, key, label string) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(20).Gap(4).Shrink(0).AlignItems(ui.Center).Label(label).FocusRing(false)
	col := t.TextMuted
	if b.Hovered() {
		col = t.Text
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).TextColor(col).FontFeatures("tnum").SingleLine()
		sf(c, "chevron.right", svgChevronRight, 9).Color(col)
	})
	return b.Clicked()
}

func renderHomeTile(c *ui.Context, it homeTile, w, h float32) {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("home-win-" + it.key)).Width(w).Shrink(0).AlignItems(ui.Stretch).Label(it.app + " " + it.title).FocusRing(false)
	if it.menu != nil {
		b.ContextMenu(it.menu)
	}
	edge, shade := t.Text.Alpha(0.12), ui.RGBA(0, 0, 0, 0)
	if b.Hovered() {
		edge, shade = t.Text.Alpha(0.36), ui.RGBA(0, 0, 0, 0.3)
	}
	b.AnimatePose(liftPose(b, 3, 0.98), ui.Snappy)
	b.Children(func() {
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			box := ui.Box(c).FillWidth().Height(h).Radius(10).Clip().Background(glassFill(t)).Border(1, edge).Shadow(0, 8, 20, 0, shade).
				Transition(ui.ElementTransition{Duration: 140 * time.Millisecond, Colors: true, Shadows: true})
			if it.term {
				box.Background(termCardBg)
			}
			box.Children(func() {
				lines := lastLines(it.text, int((h-16)/13))
				switch {
				case it.still != nil:
					ui.Image(c, it.still).Fill().Fit(ui.Cover).ObjectPosition(0, 0).Label(it.title + tr(" 窗口预览"))
				case len(lines) > 0:
					ui.Column(c).Fill().Padding(8, 10).Children(func() {
						for _, l := range lines {
							ui.Text(c, l).FontSize(9.5).Font("monospace").TextColor(ui.RGBA(235, 235, 245, 0.72)).Height(13).SingleLine()
						}
					})
				default:
					ic, svg, col := "macwindow", svgWindow, t.TextMuted
					if it.term {
						ic, svg, col = "apple.terminal", svgTerminal, ui.RGBA(235, 235, 245, 0.5)
					}
					ui.Box(c).Fill().Center().Children(func() { sf(c, ic, svg, 24).Color(col) })
				}
			})
			ui.Row(c).FillWidth().Height(18).Gap(6).Padding(0, 2).AlignItems(ui.Center).Children(func() {
				ui.Text(c, it.title).FontSize(12.5).FontWeight(500).TextColor(t.Text).SingleLine().Shrink(1).MinWidth(0)
				if it.app != it.title && it.end == nil {
					ui.Text(c, it.app).FontSize(12).TextColor(t.TextMuted).SingleLine().Shrink(0).MaxWidth(w * 0.4)
				}
				if it.end != nil {
					ui.Spacer(c)
					it.end()
				}
			})
		})
	})
	if b.Clicked() {
		it.open()
	}
}

// liftPose is how something to click answers the pointer: it rises under it, and gives as it is pressed.
func liftPose(b ui.Element, up, pressed float32) ui.Pose {
	switch {
	case b.Pressed():
		return ui.Pose{Scale: pressed}
	case b.Hovered():
		return ui.Pose{Y: -up}
	}
	return ui.Pose{}
}

// lastLines is the end of a terminal's text, without the empty lines under it.
func lastLines(text string, n int) []string {
	text = strings.TrimRight(text, " \t\r\n")
	if text == "" || n <= 0 {
		return nil
	}
	lines := strings.Split(text, "\n")
	blank := false
	lines = slices.DeleteFunc(lines, func(l string) bool { // one empty line says as much as ten
		was := blank
		blank = strings.TrimSpace(l) == ""
		return blank && was
	})
	return lines[max(0, len(lines)-n):]
}

// MARK: What is behind it

// ambient is a computer's desktop picture washed out to a few soft colors, one for each theme: text on
// it reads whatever the picture is.
type ambient struct{ dark, light *ui.Bitmap }

// ambientOf is it, nil until it is made.
func (a *App) ambientOf(host string) *ambient {
	if amb, ok := a.ambients[host]; ok || host == "" {
		return amb
	}
	var saved savedWallpaper
	if a.records != nil && a.readRecord(host, recWallpaper, &saved) {
		a.makeAmbient(host, saved.JPEG)
	} else {
		a.setAmbient(host, nil)
	}
	return nil
}

func (a *App) setAmbient(host string, amb *ambient) {
	if a.ambients == nil {
		a.ambients = map[string]*ambient{}
	}
	a.ambients[host] = amb
}

func (a *App) makeAmbient(host string, data []byte) {
	if _, ok := a.ambients[host]; !ok {
		a.setAmbient(host, nil) // being made: once
	}
	go func() {
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return
		}
		dark, light := washOut(img)
		a.runUI(func() { a.setAmbient(host, &ambient{ui.NewBitmap(dark), ui.NewBitmap(light)}) })
	}()
}

// washOut makes both pictures of an ambient.
func washOut(img image.Image) (dark, light *image.RGBA) {
	const w, h, bigW, bigH = 8, 6, 320, 240
	small := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.BiLinear.Scale(small, small.Bounds(), img, img.Bounds(), draw.Src, nil)
	tint := func(toward color.RGBA, mix func(lum float64) float64) *image.RGBA {
		few := image.NewRGBA(small.Bounds())
		for y := range h {
			for x := range w {
				p := small.RGBAAt(x, y)
				k := mix((0.2126*float64(p.R) + 0.7152*float64(p.G) + 0.0722*float64(p.B)) / 255)
				at := func(from, to uint8) uint8 { return uint8(float64(from)*k + float64(to)*(1-k)) }
				few.SetRGBA(x, y, color.RGBA{at(p.R, toward.R), at(p.G, toward.G), at(p.B, toward.B), 255})
			}
		}
		out := image.NewRGBA(image.Rect(0, 0, bigW, bigH))
		draw.CatmullRom.Scale(out, out.Bounds(), few, few.Bounds(), draw.Src, nil)
		return out
	}
	// The brighter a place, the less of it is left for light text; the darker, the less for dark text.
	dark = tint(color.RGBA{20, 21, 27, 255}, func(lum float64) float64 { return min(0.3, 0.075/max(lum, 0.01)) })
	light = tint(color.RGBA{246, 246, 249, 255}, func(lum float64) float64 { return 0.14 + 0.22*lum })
	return dark, light
}

// renderAmbient puts it behind the main area on a computer's 主页. Its place is always taken: what is
// after it would otherwise be made anew when it comes, and lose the focus.
func (a *App) renderAmbient(c *ui.Context) {
	under := ui.Box(c.Key("home-ambient")).Absolute().Left(0).Right(0).Top(0).Bottom(0).ZIndex(-1)
	if a.mode == modeWindowStream || a.page != navDevices || a.showingAllDevices() {
		return
	}
	d := a.chosenDevice()
	host := ""
	switch d.kind {
	case devPC:
		if host = d.pc.id; a.conn != nil && a.sideConnected(d.pc) {
			host = firstNonEmpty(a.snapshot.Host.HostID, host)
		}
	case devOffline:
		host = d.offline.DeviceID
	}
	amb := a.ambientOf(host)
	if amb == nil {
		return
	}
	bmp := amb.light
	if c.Theme().Dark {
		bmp = amb.dark
	}
	fade := &ui.Motion{}
	under.Children(func() {
		ui.Image(c.Key("home-ambient-"+host), bmp).Absolute().Fill().Fit(ui.FillBox).
			Transition(shownMotion(c, ui.ElementTransition{Duration: 2 * homeSwitch, Colors: true, Enter: fade, Exit: fade}))
	})
}
