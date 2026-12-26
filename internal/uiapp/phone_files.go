package uiapp

import (
	"bytes"
	"cmp"
	"fmt"
	"image/jpeg"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/host"
)

// MARK: - Files to and from a phone
//
// A phone has no 传输 of its own here, as a computer has: its page lists the files that went either
// way, kept as a computer's messages are (records.go). The foot of the sidebar says what a phone is
// sending, then what it sent until that is looked at: a notification is easily missed, and the system
// shows none with AnyRemote's banners turned off.

// phoneFilesState lives on App.
type phoneFilesState struct {
	receiving map[string]host.ReceivedFile // on their way here, by device and upload
	phoneNews map[string]*phoneNews        // by device
}

// phoneNews is what a phone sent since its page was last looked at.
type phoneNews struct {
	name, last string // the phone's, and the path of the newest
	files      int
}

func receivingKey(f host.ReceivedFile) string { return f.DeviceID + "/" + f.UploadID }

// isOnlineComputer is whether id is one of the computers listed, whose files go in its 传输.
func (a *App) isOnlineComputer(id string) bool {
	return slices.ContainsFunc(a.sidebarComputers(), func(sc sideComputer) bool { return sc.id == id })
}

// noteReceiving is told of a file on its way here, or that it broke off.
func (a *App) noteReceiving(f host.ReceivedFile) {
	if f.Failed {
		delete(a.receiving, receivingKey(f))
		return
	}
	if a.isOnlineComputer(f.DeviceID) {
		return
	}
	if a.receiving == nil {
		a.receiving = map[string]host.ReceivedFile{}
	}
	a.receiving[receivingKey(f)] = f
}

func (a *App) addPhoneNews(id, name, path string) {
	if a.phoneNews == nil {
		a.phoneNews = map[string]*phoneNews{}
	}
	n := a.phoneNews[id]
	if n == nil {
		n = &phoneNews{}
		a.phoneNews[id] = n
	}
	n.name, n.last = name, path
	n.files++
}

// receivingFrom is what is on its way from any of the devices, in a steady order.
func (a *App) receivingFrom(ids ...string) []host.ReceivedFile {
	var out []host.ReceivedFile
	for _, key := range slices.Sorted(maps.Keys(a.receiving)) {
		if f := a.receiving[key]; slices.Contains(ids, f.DeviceID) {
			out = append(out, f)
		}
	}
	return out
}

func receivingText(f host.ReceivedFile) string {
	pct := int64(0)
	if f.Size > 0 {
		pct = f.Got * 100 / f.Size
	}
	return fmt.Sprintf(tr("接收 %d%% · %s"), pct, filepath.Base(f.Path))
}

// phoneIDs is every ID the phone of a row goes by: its row can be the account's or Tailscale's, or one
// of before it was set up again (myPhones), while what it sends comes under its own.
func (a *App) phoneIDs(p myPhone) []string {
	ids := []string{p.id}
	add := func(id, name string) {
		if name != "" && sameDeviceName(name, p.name) && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, d := range a.accountDevices() {
		if !d.IsSelf && !d.isComputer() {
			add(d.DeviceID, d.DeviceName)
		}
	}
	if a.localHost != nil {
		for _, tp := range a.localHost.TrustedPeers() {
			add(tp.DeviceID, tp.DeviceName)
		}
		for _, cl := range a.localHost.ActiveClients() {
			add(cl.DeviceID, cl.DeviceName)
		}
	}
	return ids
}

// phoneFiles is what went to and from a phone, the newest first.
func (a *App) phoneFiles(ids []string) []chatItem {
	var items []chatItem
	for _, id := range ids {
		items = append(items, a.chatOf(id)...)
	}
	slices.SortStableFunc(items, func(x, y chatItem) int { return cmp.Or(y.at.Compare(x.at), cmp.Compare(y.id, x.id)) })
	return items
}

// openPhoneFiles shows what a phone sent: on its page, or in the folder when it has none.
func (a *App) openPhoneFiles(id string) {
	n := a.phoneNews[id]
	delete(a.phoneNews, id)
	for _, d := range a.desktopDevices() {
		switch {
		case d.kind == devPhone && slices.Contains(a.phoneIDs(d.phone), id):
			a.chooseDevice(d)
			return
		case d.kind == devOffline && orderID(d) == id: // a computer not found on the network
			a.openTab(d, navChat)
			return
		}
	}
	if n != nil {
		mygo.Shell.ShowItemInFolder(n.last)
	}
}

// renderSidebarPhoneFiles is a row for each phone sending files, or having sent some not looked at yet.
func (a *App) renderSidebarPhoneFiles(c *ui.Context) {
	names := map[string]string{}
	for id, n := range a.phoneNews {
		names[id] = n.name
	}
	for _, f := range a.receiving {
		names[f.DeviceID] = firstNonEmpty(f.DeviceName, tr("未命名设备"))
	}
	if len(names) == 0 {
		return
	}
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(2).Padding(4, sideInset, 0, sideInset).Shrink(0).Children(func() {
		for _, id := range slices.Sorted(maps.Keys(names)) {
			sub, coming := "", a.receivingFrom(id)
			switch n := a.phoneNews[id]; {
			case len(coming) > 0:
				sub = receivingText(coming[0])
			case n.files > 1:
				sub = fmt.Sprintf(tr("发来 %d 个文件"), n.files)
			default:
				sub = fmt.Sprintf(tr("发来 %s"), filepath.Base(n.last))
			}
			b := ui.ButtonBase(c.Key("side-got-"+id)).FillWidth().Height(46).Padding(0, 10, 0, 8).Radius(10).Gap(10).
				AlignItems(ui.Center).Label(names[id] + " " + sub).FocusRing(false)
			sideFill(c, b, false)
			b.Children(func() {
				deviceTile(c, sideDevice{kind: devPhone}, 30)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, names[id]).FontSize(13.5).FontWeight(500).TextColor(t.Text).SingleLine()
					ui.Text(c, sub).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().TruncateMiddle()
				})
				if len(coming) > 0 {
					ui.Spinner(c).Size(12, 12)
				} else {
					ui.Box(c).Size(8, 8).Radius(4).Shrink(0).Background(macAccent(t))
				}
			})
			if b.Clicked() {
				a.openPhoneFiles(id)
			}
		}
	})
}

// renderPhoneFiles lists, on a phone's page, what went to and from it.
func (a *App) renderPhoneFiles(c *ui.Context, p myPhone) {
	ids := a.phoneIDs(p)
	for _, id := range ids {
		delete(a.phoneNews, id) // here it is
	}
	coming, items := a.receivingFrom(ids...), a.phoneFiles(ids)
	if len(coming)+len(items) == 0 {
		return
	}
	t := c.Theme()
	ui.Column(c.Key("phone-files")).FillWidth().MaxWidth(520).Margin(26, 0, 0, 0).Gap(8).Children(func() {
		ui.Text(c, tr("互传的文件")).FontSize(12.5).FontWeight(600).TextColor(t.TextMuted).Padding(0, 4).SingleLine()
		groupedCard(c, func() {
			first := true
			line := func() {
				if !first {
					ui.Box(c).FillWidth().Padding(0, 0, 0, 62).Children(func() {
						ui.Box(c).FillWidth().Height(0.5).Background(t.Text.Alpha(0.08))
					})
				}
				first = false
			}
			for _, f := range coming {
				line()
				a.phoneFileRow(c, "in-"+f.UploadID, filepath.Base(f.Path), receivingText(f), t.TextMuted, nil, func() {
					ui.Spinner(c).Size(14, 14)
				})
			}
			for _, it := range items {
				line()
				sub, col := phoneFileLine(it), t.TextMuted
				if it.state == chatFailed {
					col = t.Danger
				}
				key := fmt.Sprint(it.id)
				a.phoneFileRow(c, key, it.name, sub, col, it.image, func() {
					switch {
					case it.state == chatSending:
						ui.Spinner(c).Size(14, 14)
					case it.kind == chatGot && macLink(c, "phone-show-"+key, tr("在文件夹中显示")):
						if fileThere(it.saved) {
							mygo.Shell.ShowItemInFolder(it.saved)
						} else {
							c.Toast(tr("文件已经不在原来的位置"))
						}
					}
				})
			}
		})
	})
}

// phoneFileLine is which way a file went, when, and its size, or what became of it.
func phoneFileLine(it chatItem) string {
	switch {
	case it.state == chatSending:
		return tr("正在发送…")
	case it.state == chatFailed:
		return tr("没发出去：") + it.err
	case it.kind == chatGot:
		return tr("收到") + " · " + shortWhen(it.at) + " · " + humanSize(it.size)
	}
	return tr("已发送") + " · " + shortWhen(it.at) + " · " + humanSize(it.size)
}

func (a *App) phoneFileRow(c *ui.Context, key, name, sub string, subCol ui.Color, pic *ui.Bitmap, end func()) {
	t := c.Theme()
	ui.Row(c.Key("phone-file-"+key)).FillWidth().MinHeight(54).Padding(8, 12).Gap(12).AlignItems(ui.Center).Children(func() {
		if pic != nil {
			ui.Image(c, pic).Fit(ui.Cover).Size(38, 38).Radius(7).Shrink(0).Label(name)
		} else {
			ui.Box(c).Size(38, 38).Radius(7).Shrink(0).Center().Background(macAccent(t).Alpha(0.16)).Children(func() {
				ext := []rune(strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), ".")))
				ui.Text(c, string(ext[:min(len(ext), 4)])).FontSize(9).FontWeight(700).TextColor(macAccent(t))
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, name).FontSize(13).FontWeight(500).SingleLine().TruncateMiddle()
			ui.Text(c, sub).FontSize(11.5).TextColor(subCol).FontFeatures("tnum").SingleLine()
		})
		ui.Row(c).Shrink(0).AlignItems(ui.Center).Children(end)
	})
}

// thumbBitmap is a message's small picture, nil without one. A phone's photos are listed with these:
// whole, a few of them would take hundreds of megabytes.
func thumbBitmap(thumb []byte) *ui.Bitmap {
	if img, err := jpeg.Decode(bytes.NewReader(thumb)); err == nil {
		return ui.NewBitmap(img)
	}
	return nil
}
