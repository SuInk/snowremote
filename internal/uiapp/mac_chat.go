package uiapp

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - 传输
//
// Everything that goes between this Mac and the connected computer, as a conversation: text typed
// here lands on the computer's clipboard; files and pictures (picked, dropped, or copied here) are
// saved in its 下载/AnyRemote; what the computer copies arrives here, ready to copy. The 同步剪贴板
// switch in the bar is the same setting as 粘贴时自动同步本机剪贴板. A phone's page is the same
// conversation (phone_files.go), only that the phone is the one connected to this Mac.

type chatKind int

const (
	chatText chatKind = iota // text sent from here to the computer's clipboard
	chatClip                 // the computer's clipboard, or text a phone sent, arrived here
	chatFile                 // a file or picture sent from here
	chatGot                  // a file the other sent, saved here
)

type chatState int

const (
	chatSending chatState = iota
	chatDone
	chatFailed
	chatQueued // written while the computer was away: goes out once it is back
)

type chatItem struct {
	id     int
	hostID string
	kind   chatKind
	text   string
	name   string
	size   int64
	saved  string // where the computer put a file
	path   string // the file on this Mac, while it is still to send
	image  *ui.Bitmap
	thumb  []byte // image, as a small JPEG to keep
	state  chatState
	err    string
	at     time.Time
}

type macChatState struct {
	chatItems  []chatItem
	chatSeq    int
	chatUnread int
	chatDraft  string
	chatDrafts map[string]string // what is typed to the others, by device
	chatShown  string            // the device chatDraft and chatScroll are of
	chatAsking bool              // askChatClipboard is at it
	chatLast   string            // the last text either side put on a clipboard, so an echo isn't shown twice
	chatScroll ui.ScrollState
}

// chatHost is the connected computer's id, which chat items belong to.
func (a *App) chatHost() string {
	if a.snapshot.Host.HostID != "" {
		return a.snapshot.Host.HostID
	}
	if a.conn != nil {
		return a.conn.Endpoint()
	}
	return ""
}

// chatPeer is the computer the 传输 page is with: the connected one, else the one away that is chosen.
func (a *App) chatPeer() string {
	if a.mode != modeWindowStream && (a.conn == nil || a.page == navChat) {
		if d, ok := a.awayDevice(); ok {
			return d.offline.DeviceID
		}
	}
	return a.chatHost()
}

// chatTo is who a conversation is with.
type chatTo struct {
	id    string   // what is sent goes to it; empty when there is nobody to send to
	ids   []string // whose messages are shown: a phone can have several IDs
	name  string   // a phone's
	phone bool
}

// computerChat is the conversation with the computer 传输 is about.
func (a *App) computerChat() chatTo {
	id := a.chatPeer()
	return chatTo{id: id, ids: []string{id}}
}

// chatAway is whether what is written now has to wait for the other to be there.
func (a *App) chatAway(to chatTo) bool {
	if to.phone {
		return !a.phoneControlling(myPhone{id: to.id})
	}
	return a.conn == nil || to.id != a.chatHost()
}

func (a *App) addChat(it chatItem) int {
	a.chatSeq++
	it.id = a.chatSeq
	if it.hostID == "" {
		it.hostID = a.chatHost()
	}
	it.at = time.Now()
	a.loadChat(it.hostID)
	a.chatItems = append(a.chatItems, it)
	if n := len(a.chatOf(it.hostID)) - chatKept; n > 0 {
		a.chatItems = slices.DeleteFunc(a.chatItems, func(old chatItem) bool {
			if old.hostID != it.hostID || n <= 0 || old.state == chatQueued {
				return false
			}
			n--
			return true
		})
	}
	a.saveChat(it.hostID)
	return it.id
}

func (a *App) updateChat(id int, fn func(*chatItem)) {
	for i := range a.chatItems {
		if a.chatItems[i].id == id {
			fn(&a.chatItems[i])
			a.saveChat(a.chatItems[i].hostID)
			return
		}
	}
}

// noteRemoteClipboard shows what the computer copied, unless it is what was just sent from here,
// and answers whether it was anything new.
func (a *App) noteRemoteClipboard(text string) bool {
	if strings.TrimSpace(text) == "" || text == a.chatLast {
		return false
	}
	a.chatLast = text
	a.addChat(chatItem{kind: chatClip, text: text, state: chatDone})
	if !(a.page == navChat && a.mode != modeWindowStream) {
		a.chatUnread++
	}
	return true
}

// askChatClipboard asks for what the computer copied every few seconds while 传输 is shown: the
// computer tells of a new copy by itself only while a window is watched.
func (a *App) askChatClipboard() {
	if a.chatAsking {
		return
	}
	a.chatAsking = true
	go func() {
		for {
			more := make(chan bool, 1)
			a.runUI(func() {
				a.chatAsking = a.page == navChat && a.mode != modeWindowStream && a.conn != nil
				if a.chatAsking {
					conn := a.conn
					go func() { _ = conn.RequestClipboard() }()
				}
				more <- a.chatAsking
			})
			select {
			case m := <-more:
				if !m {
					return
				}
			case <-time.After(time.Minute): // the app is closing
				return
			}
			time.Sleep(3 * time.Second)
		}
	}()
}

// sendChatText puts text on the other's clipboard, once it is there.
func (a *App) sendChatText(to chatTo, text string) {
	if to.id == "" || strings.TrimSpace(text) == "" {
		return
	}
	it := chatItem{hostID: to.id, kind: chatText, text: text}
	switch {
	case a.chatAway(to):
		it.state = chatQueued
		a.addChat(it)
	case to.phone:
		a.sendPhoneText(to.id, a.addChat(it), text)
	default:
		a.sendChatItemText(a.addChat(it), text)
	}
}

func (a *App) sendChatItemText(id int, text string) {
	a.chatLast = text
	err := a.conn.SyncClipboard(text)
	a.updateChat(id, func(it *chatItem) {
		if err != nil {
			it.state, it.err = chatFailed, err.Error()
		} else {
			it.state = chatDone
		}
	})
}

// sendChatClipboard sends what is copied on this Mac: files as files, a picture as a PNG, text as text.
func (a *App) sendChatClipboard(c *ui.Context, to chatTo) {
	if to.id == "" {
		return
	}
	data := c.Services().ReadClipboardData(transfer.FileList, transfer.PNG, transfer.Text)
	if files, err := data.Files(); err == nil && len(files) > 0 {
		a.sendChatFiles(to, files)
		return
	}
	if b, err := data.Read(transfer.PNG); err == nil && len(b) > 0 {
		dir, err := os.MkdirTemp("", "anyremote-clip-")
		if a.chatAway(to) { // it waits, maybe for days: not where the system tidies up
			dir = filepath.Join(dirOrDefault(a.configDir), "outbox")
			err = os.MkdirAll(dir, 0o700)
		}
		if err == nil {
			p := filepath.Join(dir, fmt.Sprintf(tr("剪贴板图片 %s.png"), time.Now().Format("150405")))
			if os.WriteFile(p, b, 0o600) == nil {
				a.sendChatFiles(to, []string{p})
				return
			}
		}
	}
	if text := c.Services().ReadClipboard(); text != "" {
		a.sendChatText(to, text)
		return
	}
	c.Toast(tr("本机剪贴板是空的"))
}

// pickAndSendFiles asks for files and sends them, logging them in 传输.
func (a *App) pickAndSendFiles(to chatTo) {
	if to.id == "" {
		return
	}
	win, title := a.win, tr("发送文件到电脑")
	if to.phone {
		title = fmt.Sprintf(tr("发送文件到 %s"), to.name)
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       title,
			ButtonLabel: tr("发送"),
			Multiple:    true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.runUI(func() {
			a.sendChatFiles(to, paths)
			if to.phone { // asked for from a menu, maybe: its page says how it goes
				a.openPhoneChat(to.id)
				return
			}
			if !(a.page == navChat && a.mode != modeWindowStream) {
				a.pendingToast = fmt.Sprintf(tr("正在发送 %d 个文件到电脑…"), len(paths))
			}
		})
	}()
}

// sendChatFiles sends files to the computer's 下载/AnyRemote, or a phone, one chat item each.
func (a *App) sendChatFiles(to chatTo, paths []string) {
	if to.id == "" {
		return
	}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		it := chatItem{hostID: to.id, kind: chatFile, name: filepath.Base(p), size: st.Size()}
		if isPictureName(p) && st.Size() < 30<<20 {
			it.image, it.thumb = loadPicture(p)
		}
		switch {
		case a.chatAway(to):
			it.state, it.path = chatQueued, p
			a.addChat(it)
		case to.phone:
			a.sendPhoneFile(to.id, a.addChat(it), p)
		default:
			a.sendChatFile(a.addChat(it), p)
		}
	}
}

// sendChatFile sends the file of a message, there or queued.
func (a *App) sendChatFile(id int, p string) {
	conn := a.conn
	if !fileThere(p) {
		a.updateChat(id, func(it *chatItem) {
			it.state, it.err, it.path = chatFailed, tr("文件已经不在原来的位置"), ""
		})
		return
	}
	a.updateChat(id, func(it *chatItem) { it.state = chatSending })
	outbox := filepath.Join(dirOrDefault(a.configDir), "outbox")
	go func() {
		var res protocol.FileResult
		f, err := os.Open(p)
		if err == nil {
			defer f.Close()
			var st os.FileInfo
			if st, err = f.Stat(); err == nil {
				res, err = conn.SendFile(fmt.Sprintf("c-%d-%d", id, time.Now().UnixNano()), filepath.Base(p), f, st.Size(), 0, false)
			}
		}
		a.runUI(func() {
			a.updateChat(id, func(it *chatItem) {
				it.path = ""
				switch {
				case err != nil:
					it.state, it.err = chatFailed, err.Error()
				case !res.OK && res.Error != "":
					it.state, it.err = chatFailed, res.Error
				default:
					it.state, it.saved = chatDone, res.Path
				}
				if filepath.Dir(p) == outbox { // our own copy of the clipboard
					_ = os.Remove(p)
				}
			})
		})
	}()
}

func isPictureName(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif":
		return true
	}
	return false
}

// loadPicture is a picture's small copy, to show and to keep.
func loadPicture(p string) (*ui.Bitmap, []byte) {
	f, err := os.Open(p)
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, nil
	}
	thumb := chatThumb(img)
	return thumbBitmap(thumb), thumb
}

// thumbBitmap is a message's small picture, nil without one. Shown whole, a few of a phone's photos
// would take hundreds of megabytes.
func thumbBitmap(thumb []byte) *ui.Bitmap {
	if img, err := jpeg.Decode(bytes.NewReader(thumb)); err == nil {
		return ui.NewBitmap(img)
	}
	return nil
}

// pictureSize is how large a picture of w by h is shown: its own shape, in a square.
func pictureSize(w, h int) (float32, float32) {
	const side, least = 240, 64
	if w <= 0 || h <= 0 {
		return side, side
	}
	k := min(1, side/float32(max(w, h)/2)) // the thumb is for a 2x screen
	return max(least, float32(w)/2*k), max(least, float32(h)/2*k)
}

// renderChatToolbar is 传输's bar: whether the clipboards follow each other.
func (a *App) renderChatToolbar(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, tr("同步剪贴板")).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)
	on := a.settings.AutoClipboardSync
	if macSwitch(c.Key("chat-sync"), &on).Label(tr("同步剪贴板")).Tooltip(tr("电脑复制的文字自动放到这台 Mac 的剪贴板，粘贴到远程窗口时先发本机的剪贴板")).Changed() {
		a.settings.AutoClipboardSync = on
		a.saveSettings()
	}
}

// renderMacChat is a computer's 传输.
func (a *App) renderMacChat(c *ui.Context) {
	to := a.computerChat()
	if !a.chatAway(to) {
		a.chatUnread = 0
		a.askChatClipboard()
	}
	a.renderChat(c, to)
}

// showChat makes the draft and the place in the list those of the conversation now on screen.
func (a *App) showChat(id string) {
	if a.chatShown == id {
		return
	}
	if a.chatShown != "" {
		if a.chatDrafts == nil {
			a.chatDrafts = map[string]string{}
		}
		a.chatDrafts[a.chatShown] = a.chatDraft
		a.chatDraft = a.chatDrafts[id]
	}
	a.chatShown = id
	a.chatScroll = ui.ScrollState{Y: math.MaxFloat32}
}

// messagesWith is what went either way, the oldest first.
func (a *App) messagesWith(ids []string) []chatItem {
	var items []chatItem
	for _, id := range ids {
		items = append(items, a.chatOf(id)...)
	}
	if len(ids) > 1 {
		slices.SortStableFunc(items, func(x, y chatItem) int { return x.at.Compare(y.at) })
	}
	return items
}

// renderChat is a conversation, and the box to send from.
func (a *App) renderChat(c *ui.Context, to chatTo) {
	t := c.Theme()
	a.showChat(to.id)
	q := queryOf(a.chatQuery)
	items := slices.DeleteFunc(a.messagesWith(to.ids), func(it chatItem) bool { return !nameMatches(it.text+" "+it.name, q) })
	coming := a.receivingFrom(to.ids...)
	area := ui.Column(c.Key("chat-area")).Grow(1).Basis(0).FillWidth()
	if files := area.DroppedFiles(); len(files) > 0 {
		a.sendChatFiles(to, files)
	}
	area.Children(func() {
		if len(items)+len(coming) == 0 {
			ui.Column(c).Grow(1).Basis(0).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(0, 40).Gap(8).Children(func() {
				sf(c, "bubble.left.and.text.bubble.right", svgChat, 28).Color(t.TextMuted)
				if q != "" {
					ui.Text(c, tr("没有符合的消息")).FontSize(13).TextColor(t.TextMuted)
					return
				}
				title, text := tr("和这台电脑互传文字、图片和文件"), tr("把文件拖到这里，或用下面的按钮发送。电脑上复制的文字会出现在这里。")
				if to.phone {
					title, text = tr("和这台手机互传文字、图片和文件"), tr("把文件拖到这里，或用下面的按钮发送。手机在「传输」里发来的会出现在这里。")
				}
				ui.Text(c, title).FontSize(14).FontWeight(600)
				ui.Text(c, text).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
			})
		} else {
			if a.chatScroll.Y >= a.chatScroll.MaxY { // at the end: follow what arrives
				a.chatScroll.Y = math.MaxFloat32
			}
			ui.Scroll(c.Key("chat-scroll")).Grow(1).Basis(0).FillWidth().TrackScroll(&a.chatScroll).Children(func() {
				ui.Column(c).FillWidth().Padding(18, 24, 18, 24).Gap(14).Children(func() {
					var last time.Time
					for _, it := range items {
						if it.at.Sub(last) > 10*time.Minute {
							ui.Text(c, shortWhen(it.at)).FontSize(11).TextColor(t.TextMuted).AlignSelf(ui.Center)
						}
						last = it.at
						a.renderChatItem(c, it, to.phone)
					}
					for _, f := range coming {
						ui.Row(c.Key("chat-in-" + f.UploadID)).FillWidth().Children(func() {
							chatFileCard(c, filepath.Base(f.Path), receivingText(f), true)
						})
					}
				})
			})
		}
		a.renderChatComposer(c, to)
	})
}

// chatFileCard is a file in the conversation, with a spinner while it is on its way.
func chatFileCard(c *ui.Context, name, sub string, busy bool) {
	t := c.Theme()
	ui.Row(c).Width(300).Padding(10, 12).Gap(12).Radius(14).AlignItems(ui.Center).Background(t.Text.Alpha(0.08)).Children(func() {
		ui.Box(c).Size(34, 40).Radius(5).Shrink(0).Center().Background(macAccent(t).Alpha(0.16)).Children(func() {
			ext := []rune(strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), ".")))
			ui.Text(c, string(ext[:min(len(ext), 4)])).FontSize(9).FontWeight(700).TextColor(macAccent(t))
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, name).FontSize(13).FontWeight(500).SingleLine().TruncateMiddle()
			ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
		})
		if busy {
			ui.Spinner(c).Size(14, 14)
		}
	})
}

func (a *App) renderChatItem(c *ui.Context, it chatItem, phone bool) {
	t := c.Theme()
	mine := it.kind != chatClip && it.kind != chatGot
	ui.Row(c.Key(fmt.Sprintf("chat-%d", it.id))).FillWidth().Children(func() {
		if mine {
			ui.Spacer(c)
		}
		if it.state == chatQueued { // it can still be taken back
			if barIcon(c, fmt.Sprintf("chat-drop-%d", it.id), "xmark", svgClose, tr("不发了"), false).AlignSelf(ui.Center).Clicked() {
				a.dropQueued(it.id)
			}
		}
		ui.Column(c).MaxWidth(440).Shrink(1).MinWidth(0).Gap(4).AlignItems(map[bool]ui.Align{true: ui.End, false: ui.Start}[mine]).Children(func() {
			switch it.kind {
			case chatClip:
				if !phone { // copied there, not written to be sent
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
						sf(c, "doc.on.clipboard", svgClipboard, 11).Color(t.TextMuted)
						ui.Text(c, tr("电脑的剪贴板")).FontSize(11).TextColor(t.TextMuted)
					})
				}
				ui.Box(c).Padding(9, 13).Radius(14).Background(t.Text.Alpha(0.08)).Children(func() {
					text := ui.Text(c, it.text).FontSize(13).Selectable()
					if !phone {
						text.FontSize(12.5).Font("monospace")
					}
				})
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if macButton(c.Key(fmt.Sprintf("chat-cp-%d", it.id)), tr("拷贝"), false).Height(24).Clicked() {
						c.WriteClipboard(it.text)
						a.chatLast = it.text
						c.Toast(tr("已拷贝"))
					}
					if phone || a.settings.AutoClipboardSync {
						ui.Text(c, tr("已放到这台 Mac 的剪贴板")).FontSize(11).TextColor(t.TextMuted)
					}
				})
			case chatText:
				ui.Box(c).Padding(9, 13).Radius(14).Background(macAccent(t)).Children(func() {
					ui.Text(c, it.text).FontSize(13).TextColor(ui.RGB(255, 255, 255)).Selectable()
				})
				where := tr("已放到电脑的剪贴板")
				if phone {
					where = tr("已放到手机的剪贴板")
				}
				ui.Text(c, chatStatus(it, where)).FontSize(11).TextColor(chatStatusColor(t, it))
			case chatFile, chatGot:
				if it.image != nil {
					ui.Image(c, it.image).Fit(ui.Cover).Size(pictureSize(it.image.Size())).Radius(12).Label(it.name)
				} else {
					chatFileCard(c, it.name, humanSize(it.size), it.state == chatSending)
				}
				where := tr("已存到电脑的 下载/AnyRemote")
				switch {
				case phone:
					where = tr("已发到手机")
				case it.saved != "":
					where = tr("已存到电脑：") + shortHomePath(it.saved)
				}
				if it.kind == chatGot {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tr("已存到「下载」")).FontSize(11).TextColor(t.TextMuted)
						if macLink(c, fmt.Sprintf("chat-show-%d", it.id), tr("在文件夹中显示")) {
							if fileThere(it.saved) {
								mygo.Shell.ShowItemInFolder(it.saved)
							} else {
								c.Toast(tr("文件已经不在原来的位置"))
							}
						}
					})
					return
				}
				ui.Text(c, chatStatus(it, where)).FontSize(11).TextColor(chatStatusColor(t, it)).SingleLine().TruncateMiddle()
			}
		})
	})
}

func chatStatus(it chatItem, done string) string {
	switch it.state {
	case chatSending:
		return tr("正在发送…")
	case chatQueued:
		return tr("等它上线就发")
	case chatFailed:
		return tr("没发出去：") + it.err
	}
	return done
}

func chatStatusColor(t *ui.Theme, it chatItem) ui.Color {
	switch it.state {
	case chatFailed:
		return t.Danger
	case chatQueued:
		return t.Warning
	}
	return t.TextMuted
}

// shortHomePath writes /Users/x/Downloads/... as ~/Downloads/...
func shortHomePath(p string) string {
	parts := strings.Split(p, "/")
	if len(parts) > 3 && (parts[1] == "Users" || parts[1] == "home") {
		return "~/" + strings.Join(parts[3:], "/")
	}
	return p
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// renderChatComposer is the box at the bottom: attach, send the clipboard, type.
func (a *App) renderChatComposer(c *ui.Context, to chatTo) {
	t := c.Theme()
	ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(t.Text.Alpha(0.1))
	ui.Row(c).FillWidth().Padding(12, 16, 14, 16).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		if barIcon(c, "chat-attach", "plus", svgPlus, tr("发送文件或图片"), false).Clicked() {
			a.pickAndSendFiles(to)
		}
		tip, label := tr("把这台 Mac 复制的文字、图片或文件发到电脑"), tr("发给电脑的文字")
		if to.phone {
			tip, label = tr("把这台 Mac 复制的文字、图片或文件发到手机"), tr("发给手机的文字")
		}
		if barIcon(c, "chat-clip", "doc.on.clipboard", svgClipboard, tr("发送剪贴板"), false).Tooltip(tip).Clicked() {
			a.sendChatClipboard(c, to)
		}
		hint := tr("发文字，或把文件拖进来")
		if a.chatAway(to) {
			hint = tr("先写着，等它上线就发")
		}
		in := ui.TextInput(c.Key("chat-input"), &a.chatDraft).
			Placeholder(hint).Label(label).
			Height(32).Radius(9).Padding(0, 12).Grow(1).MinWidth(0).FontSize(13).
			Background(t.Text.Alpha(0.04)).Border(0.5, t.Text.Alpha(0.16))
		ready := strings.TrimSpace(a.chatDraft) != ""
		kind := ""
		if ready {
			kind = "blue"
		}
		if (barButton(c, "chat-send", "", nil, tr("发送"), kind).Clicked() || in.Submitted()) && ready {
			a.sendChatText(to, a.chatDraft)
			a.chatDraft = ""
		}
	})
}
