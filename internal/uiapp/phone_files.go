package uiapp

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/host"
)

// MARK: - A phone's page
//
// It is the conversation with the phone, the same as a computer's 会话 (mac_chat.go) and kept the same
// way (records.go): what it writes or pastes there lands on this Mac's clipboard, what is written here
// on the phone's. The foot of the sidebar says what a phone is sending, then what files it sent until
// they are looked at: a notification is easily missed, and the system shows none with AnyRemote's
// banners turned off.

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

// isOnlineComputer is whether id is one of the computers listed, whose files go in its 会话.
func (a *App) isOnlineComputer(id string) bool {
	return slices.ContainsFunc(a.sidebarComputers(), func(sc sideComputer) bool { return sc.id == id })
}

// noteReceiving is told of a file on its way here, or that it broke off.
func (a *App) noteReceiving(f host.ReceivedFile) {
	if f.Failed {
		delete(a.receiving, receivingKey(f))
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

// phoneChat is the conversation with a phone. What is sent goes to the ID it is connected under, else
// to the one it last was; one only seen on Tailscale has never had AnyRemote here to send to.
func (a *App) phoneChat(p myPhone) chatTo {
	to := chatTo{ids: a.phoneIDs(p), name: p.name, phone: true}
	for _, id := range to.ids {
		if a.phoneControlling(myPhone{id: id}) {
			to.id = id
			return to
		}
		if to.id == "" && !strings.HasPrefix(id, "ts:") {
			to.id = id
		}
	}
	return to
}

// renderPhoneChat is a phone's page.
func (a *App) renderPhoneChat(c *ui.Context, p myPhone) {
	to := a.phoneChat(p)
	for _, id := range to.ids {
		delete(a.phoneNews, id) // here it is
	}
	if to.id == "" || a.localHost == nil && len(a.messagesWith(to.ids)) == 0 {
		a.renderAwayNote(c, tr("先在手机上连上这台电脑"))
		return
	}
	a.renderChat(c, to)
}

// noteTextReceived is told by the host of text a device put on this Mac's clipboard. A computer's is
// what it pastes into a window here: that one isn't shown.
func (a *App) noteTextReceived(id, name, text string, chat bool) {
	a.runUI(func() {
		if strings.TrimSpace(text) == "" || a.isOnlineComputer(id) {
			return
		}
		if items := a.chatOf(id); !chat && len(items) > 0 && items[len(items)-1].kind == chatClip && items[len(items)-1].text == text {
			return // pasted again
		}
		a.addChat(chatItem{hostID: id, kind: chatClip, text: text, state: chatDone})
		if chat && a.win != nil && !a.settings.FileNotifyOff {
			if a.deviceSel == "phone:"+id && a.win.IsFocused() {
				return
			}
			n := mygo.NewNotification(mygo.NotificationOptions{
				ID: "chat-" + id, Group: "chat", Title: firstNonEmpty(name, tr("未命名设备")), Body: tr("收到一条新消息"),
			})
			n.OnClick(func() {
				a.runUI(func() {
					a.bringForward()
					a.openPhoneChat(id)
				})
			})
			go func() { _ = n.Show() }()
		}
	})
}

// phoneSettles is how long a phone just connected gets to know which computer it is on, before what
// waited for it goes out.
const phoneSettles = time.Second

// noteDeviceOnline sends a phone what was written while it was away.
func (a *App) noteDeviceOnline(id, name string) {
	time.AfterFunc(phoneSettles, func() {
		a.runUI(func() {
			if a.isOnlineComputer(id) || !a.phoneControlling(myPhone{id: id}) {
				return
			}
			for _, it := range a.messagesWith(a.phoneIDs(myPhone{id: id, name: name})) {
				switch {
				case it.state != chatQueued:
				case it.kind == chatFile:
					a.sendPhoneFile(id, it.id, it.path)
				default:
					a.sendPhoneText(id, it.id, it.text)
				}
			}
		})
	})
}

// sendPhoneText sends the text of a message, there or queued, to a connected phone.
func (a *App) sendPhoneText(to string, id int, text string) {
	a.sendToPhone(id, func(srv *host.Server) error { return srv.SendText(to, text) })
}

// sendPhoneFile sends the file of a message, there or queued, to a connected phone.
func (a *App) sendPhoneFile(to string, id int, path string) {
	outbox := a.outboxDir()
	a.sendToPhone(id, func(srv *host.Server) error {
		if !fileThere(path) {
			return errors.New("文件已经不在原来的位置")
		}
		err := srv.SendFile(context.Background(), to, path)
		if filepath.Dir(path) == outbox { // our own copy of the clipboard
			_ = os.Remove(path)
		}
		return err
	})
}

func (a *App) sendToPhone(id int, send func(*host.Server) error) {
	srv := a.localHost
	if srv == nil {
		return
	}
	a.updateChat(id, func(it *chatItem) { it.state = chatSending })
	go func() {
		err := send(srv)
		a.runUI(func() {
			a.updateChat(id, func(it *chatItem) {
				it.state, it.path = chatDone, ""
				if err != nil {
					it.state, it.err = chatFailed, tr(err.Error())
				}
			})
		})
	}()
}

// openPhoneChat shows the conversation with a phone, or in the folder what it sent when it isn't listed.
func (a *App) openPhoneChat(id string) {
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
		if a.isOnlineComputer(f.DeviceID) {
			continue
		}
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
				a.openPhoneChat(id)
			}
		}
	})
}
