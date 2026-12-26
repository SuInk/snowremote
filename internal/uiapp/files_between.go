package uiapp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

// MARK: - Files a device sends this computer, and files sent from here to a phone

const (
	gotFilesWait  = 1200 * time.Millisecond // files sent together come one after another: told of once
	gotFilesBatch = time.Minute             // one that comes this soon after joins the notification
)

// gotFiles is what one device sent lately, for one notification.
type gotFiles struct {
	name   string // the device's
	paths  []string
	last   time.Time
	shown  bool
	waiter *time.Timer
}

// add takes a file in; long after the one before it starts over.
func (g *gotFiles) add(path string, now time.Time) {
	if now.Sub(g.last) > gotFilesBatch {
		g.paths, g.shown = nil, false
	}
	g.paths, g.last = append(g.paths, path), now
}

func (g *gotFiles) text() (title, body string) {
	last := filepath.Base(g.paths[len(g.paths)-1])
	if n := len(g.paths); n > 1 {
		return fmt.Sprintf(tr("%s 发来 %d 个文件"), g.name, n), fmt.Sprintf(tr("%s 等，点一下在文件夹中显示"), last)
	}
	return fmt.Sprintf(tr("%s 发来一个文件"), g.name), fmt.Sprintf(tr("%s，点一下在文件夹中显示"), last)
}

// noteFileReceived is told by the host of a file a device sends.
func (a *App) noteFileReceived(f host.ReceivedFile) {
	if !f.Done {
		a.runUI(func() { a.noteReceiving(f) })
		return
	}
	go func() { // reading a photo takes a moment, which the device would wait for
		it := gotItem(f.DeviceID, f.Path, f.Size)
		a.runUI(func() {
			delete(a.receiving, receivingKey(f))
			a.gotFile(it, f.DeviceName, f.Pasted)
		})
	}()
}

// gotItem is the message for a file that came from a device.
func gotItem(id, path string, size int64) chatItem {
	it := chatItem{hostID: id, kind: chatGot, name: filepath.Base(path), size: size, saved: path, state: chatDone}
	if isPictureName(path) && size < 30<<20 {
		it.image, it.thumb = loadPicture(path)
	}
	return it
}

// gotFile shows a file that came from a device: in the conversation with it, in the
// sidebar when it is a phone, and as a notification. One pasted into a window shows there.
func (a *App) gotFile(it chatItem, name string, pasted bool) {
	id, path := it.hostID, it.saved
	name = firstNonEmpty(name, tr("未命名设备"))
	if a.isOnlineComputer(id) {
		if !pasted {
			a.addChat(it)
		}
	} else {
		a.addChat(it)
		if !pasted {
			a.addPhoneNews(id, name, path)
		}
	}
	if pasted || a.settings.FileNotifyOff || a.win == nil { // a test has no window
		return
	}
	if a.gotFiles == nil {
		a.gotFiles = map[string]*gotFiles{}
	}
	g := a.gotFiles[id]
	if g == nil {
		g = &gotFiles{}
		a.gotFiles[id] = g
	}
	g.name = name
	g.add(path, time.Now())
	if g.waiter != nil {
		g.waiter.Stop()
	}
	g.waiter = time.AfterFunc(gotFilesWait, func() { a.runUI(func() { a.showGotFiles(id, g) }) })
}

func (a *App) showGotFiles(id string, g *gotFiles) {
	title, body := g.text()
	path := g.paths[len(g.paths)-1]
	n := mygo.NewNotification(mygo.NotificationOptions{
		ID: "files-" + id, Title: title, Body: body, Group: "files", Silent: g.shown,
	})
	g.shown = true
	n.OnClick(func() { mygo.Shell.ShowItemInFolder(path) })
	go func() { _ = n.Show() }()
}

// noteOffer is told of a file the connected computer sends. A window of its own, another process on
// a connection of its own, takes none: the main window does.
func (a *App) noteOffer(o protocol.FileOffer) {
	a.runUI(func() {
		if a.conn != nil {
			go a.takeOffer(a.conn, a.chatHost(), a.snapshot.Host.Hostname, o)
		}
	})
}

// takeOffer takes a file the connected computer sends into 下载/AnyRemote here, without asking when it is
// on the same account; from any other it takes none.
func (a *App) takeOffer(cli *clientconn.Client, id, name string, o protocol.FileOffer) {
	var path string
	var size int64
	err := cli.SameAccount(context.Background())
	if err == nil {
		path, size, err = saveOffer(cli, o)
	}
	_ = cli.AnswerOffer(o.ID, err)
	var it chatItem
	if err == nil {
		it = gotItem(id, path, size)
	}
	a.runUI(func() {
		if err != nil {
			a.pendingToast = fmt.Sprintf(tr("%s 发来的文件没收下：%s"), name, tr(err.Error()))
			return
		}
		a.gotFile(it, name, false)
	})
}

func saveOffer(cli *clientconn.Client, o protocol.FileOffer) (string, int64, error) {
	dir, err := host.UploadDir()
	if err != nil {
		return "", 0, err
	}
	f, err := os.CreateTemp(dir, ".anyremote-*.part")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(f.Name()) // gone once renamed
	n, err := cli.DownloadFile(context.Background(), o.Path, f, nil)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, err
	}
	_ = os.Chmod(f.Name(), 0o644)
	path := host.FreePath(dir, o.Name)
	return path, n, os.Rename(f.Name(), path)
}

func (a *App) fileNotifyRow(c *ui.Context) {
	macSettingRow(c, tr("收到文件时通知"), "", func() {
		on := !a.settings.FileNotifyOff
		if macSwitch(c.Key("gen-file-notify"), &on).Label(tr("收到文件时通知")).Changed() {
			a.settings.FileNotifyOff = !on
			a.saveSettings()
		}
	})
}
