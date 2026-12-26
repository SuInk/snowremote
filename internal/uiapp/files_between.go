package uiapp

import (
	"context"
	"errors"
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

// gotFile shows a file that came from a device: in 传输 when it is a computer, on its page and in the
// sidebar when it is a phone, and as a notification. One pasted into a window shows there.
func (a *App) gotFile(it chatItem, name string, pasted bool) {
	id, path := it.hostID, it.saved
	name = firstNonEmpty(name, tr("未命名设备"))
	if a.isOnlineComputer(id) {
		if !pasted {
			a.addChat(it)
		}
	} else {
		it.image = thumbBitmap(it.thumb)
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

// askSendTo picks files and sends them to a phone connected to this computer.
func (a *App) askSendTo(id, name string) {
	srv := a.localHost
	if srv == nil {
		return
	}
	switch err := srv.CanSendTo(id); {
	case errors.Is(err, host.ErrDeviceTooOld):
		a.pendingToast = fmt.Sprintf(tr("%s 上的 AnyRemote 要先更新，才能收文件"), name)
		return
	case err != nil:
		a.pendingToast = fmt.Sprintf(tr("先在 %s 上打开 AnyRemote，连上这台电脑"), name)
		return
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win, Title: fmt.Sprintf(tr("发送文件到 %s"), name), ButtonLabel: tr("发送"), Multiple: true,
		})
		if err == nil && len(paths) > 0 {
			a.runUI(func() { a.sendTo(srv, id, name, paths) })
		}
	}()
}

// sendTo sends files to a device connected to this computer, lists them on its page and says how it went.
func (a *App) sendTo(srv *host.Server, id, name string, paths []string) {
	a.pendingToast = fmt.Sprintf(tr("正在发送 %d 个文件到 %s…"), len(paths), name)
	listed := make([]int, len(paths))
	for i, p := range paths {
		it := chatItem{hostID: id, kind: chatFile, name: filepath.Base(p)}
		if st, err := os.Stat(p); err == nil {
			it.size = st.Size()
		}
		listed[i] = a.addChat(it)
	}
	go func() {
		sent := 0
		var failed error
		gone := false
		for i, p := range paths {
			var thumb []byte
			if st, err := os.Stat(p); err == nil && isPictureName(p) && st.Size() < 30<<20 {
				_, thumb = loadPicture(p)
			}
			err := failed
			if !gone {
				err = srv.SendFile(context.Background(), id, p)
			}
			a.runUI(func() {
				a.updateChat(listed[i], func(it *chatItem) {
					it.state, it.thumb, it.image = chatDone, thumb, thumbBitmap(thumb)
					if err != nil {
						it.state, it.err = chatFailed, tr(err.Error())
					}
				})
			})
			if err != nil {
				failed = err
				gone = gone || srv.CanSendTo(id) != nil // it left: the rest can't go either
				continue
			}
			sent++
		}
		a.runUI(func() {
			if failed != nil {
				a.pendingToast = fmt.Sprintf(tr("发到 %s：%d 个成功，%d 个没发出去（%s）"), name, sent, len(paths)-sent, tr(failed.Error()))
				return
			}
			a.pendingToast = fmt.Sprintf(tr("已发到 %s（%d 个）"), name, sent)
		})
	}()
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

// renderSendToPhone is a phone's page: a button to send it files, dropping them on it, and the files
// that went either way.
func (a *App) renderSendToPhone(c *ui.Context, d sideDevice) {
	a.renderSendButton(c, d)
	a.renderPhoneFiles(c, d.phone)
}

func (a *App) renderSendButton(c *ui.Context, d sideDevice) {
	if !a.phoneControlling(d.phone) {
		if a.localHost != nil {
			ui.Text(c, tr("在手机上打开 AnyRemote 连上这台电脑，就能从这里发文件给它。")).FontSize(12.5).TextColor(c.Theme().TextMuted).Margin(16, 0, 0, 0).TextAlign(ui.Center)
		}
		return
	}
	area := ui.Column(c.Key("phone-send")).Margin(20, 0, 0, 0).Padding(12, 24).Gap(8).AlignItems(ui.Center)
	if files := area.DroppedFiles(); len(files) > 0 {
		if err := a.localHost.CanSendTo(d.phone.id); err != nil {
			a.pendingToast = err.Error()
		} else {
			a.sendTo(a.localHost, d.phone.id, d.name, files)
		}
	}
	area.Children(func() {
		if deviceAction(c, "dev-act-send", "square.and.arrow.up", svgUpload, tr("发送文件"), false) {
			a.askSendTo(d.phone.id, d.name)
		}
		ui.Text(c, tr("也可以把文件拖到这里")).FontSize(12).TextColor(c.Theme().TextMuted)
	})
}
