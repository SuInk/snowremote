package uiapp

import (
	"bytes"
	"crypto/sha256"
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
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - 会话
//
// Everything that goes between this Mac and the connected computer, as a conversation: text typed
// here lands on the computer's clipboard; files and pictures (picked, dropped, or copied here) are
// saved in its 下载/SnowRemote; what the computer copies arrives here, ready to copy. The 同步剪贴板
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
	from   string // the file on this Mac it was sent from
	full   []byte // a pasted picture as it was, for this run: it is in no file
	image  *ui.Bitmap
	thumb  []byte // image, as a small JPEG to keep
	state  chatState
	err    string
	at     time.Time
}

type sideTabKind int

const (
	sideTabStats    sideTabKind = iota // 性能
	sideTabChat                        // 传输与剪贴板
	sideTabTerm                        // 终端
	sideTabWindows                     // 窗口
	sideTabFiles                       // 文件
	sideTabPorts                       // 端口转发
	sideTabLauncher                    // 新标签页 / 工具面板
)

type homeSideTab struct {
	id   int
	kind sideTabKind
}

type macChatState struct {
	chatItems      []chatItem
	chatSeq        int
	chatUnread     int
	chatDraft      string
	chatDrafts      map[string]string // what is typed to the others, by device
	chatShown       string            // the device chatDraft and chatScroll are of
	chatLast        string            // the last text either side put on a clipboard, so an echo isn't shown twice
	chatLastImgHash [32]byte          // sha256 of the last clipboard image seen or sent
	chatScroll     ui.ScrollState
	chatPasted     map[string][]pastedPicture // over the box, by who it is for
	pastedSeq      int
	homeChat       bool          // the 主页 last drawn shows the right side drawer
	homeChatW      float32       // width of the right side drawer last drawn
	homeSideTabs   []homeSideTab // open tabs inside the right side drawer (Antigravity style)
	homeSideActive int           // active tab ID in homeSideTabs
	homeSideSeq    int           // monotonic tab ID sequence
	chatPanel      bool          // chatScroll is of the 主页's
	chatDelAsk     chatDelete
	chatSelecting  bool
	chatSelected   map[int]bool
}

func (a *App) ensureSideTabs() {
	if len(a.homeSideTabs) == 0 {
		a.homeSideSeq++
		a.homeSideTabs = []homeSideTab{{id: a.homeSideSeq, kind: sideTabLauncher}}
		a.homeSideActive = a.homeSideSeq
		return
	}
	for _, tb := range a.homeSideTabs {
		if tb.id == a.homeSideActive {
			return
		}
	}
	a.homeSideActive = a.homeSideTabs[0].id
}

func (a *App) activeSideTab() *homeSideTab {
	a.ensureSideTabs()
	for i := range a.homeSideTabs {
		if a.homeSideTabs[i].id == a.homeSideActive {
			return &a.homeSideTabs[i]
		}
	}
	return &a.homeSideTabs[0]
}

func (a *App) addSideTab(kind sideTabKind) int {
	a.ensureSideTabs()
	a.homeSideSeq++
	id := a.homeSideSeq
	a.homeSideTabs = append(a.homeSideTabs, homeSideTab{id: id, kind: kind})
	a.homeSideActive = id
	return id
}

func (a *App) closeSideTab(id int) {
	idx := slices.IndexFunc(a.homeSideTabs, func(tb homeSideTab) bool { return tb.id == id })
	if idx < 0 {
		return
	}
	if len(a.homeSideTabs) == 1 {
		a.homeSideTabs[0].kind = sideTabLauncher
		return
	}
	a.homeSideTabs = slices.Delete(a.homeSideTabs, idx, idx+1)
	if a.homeSideActive == id {
		next := min(idx, len(a.homeSideTabs)-1)
		a.homeSideActive = a.homeSideTabs[next].id
	}
}

func (a *App) activeSideTabKind() sideTabKind {
	return a.activeSideTab().kind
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

// chatPeer is the computer the 会话 page is with: the connected one, else the one away that is chosen.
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

	panel float32 // its width beside a computer's picture on the 主页; 0 is the whole page
	reach func()  // connects to a computer that is there but not connected, for what is written to it
}

// waits is what to do once something was written that can't go out yet.
func (to chatTo) waits() {
	if to.reach != nil {
		to.reach()
	}
}

// computerChat is the conversation with the computer 会话 is about.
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

// noteRemoteClipboard deduplicates incoming clipboard text for background system clipboard sync.
// It does not inject passive clipboard changes into the transfer/chat message list.
func (a *App) noteRemoteClipboard(text string) bool {
	if strings.TrimSpace(text) == "" || text == a.chatLast {
		return false
	}
	a.chatLast = text
	return true
}

func (a *App) noteOwnClipboardImage(pngData []byte) {
	if len(pngData) == 0 {
		return
	}
	a.chatLastImgHash = sha256.Sum256(pngData)
}

// noteRemoteClipboardImage deduplicates incoming clipboard PNG images for background system
// clipboard sync without injecting passive clipboard changes into the transfer/chat message list.
func (a *App) noteRemoteClipboardImage(pngData []byte) bool {
	if len(pngData) == 0 {
		return false
	}
	sum := sha256.Sum256(pngData)
	if sum == a.chatLastImgHash {
		return false
	}
	a.chatLastImgHash = sum
	return true
}

// chatOnScreen is whether the conversation with the connected computer shows: its page, or its 主页 with
// room for it.
func (a *App) chatOnScreen() bool {
	switch {
	case a.mode == modeWindowStream:
		return false
	case a.page == navChat:
		return true
	case a.page != navDevices || !a.homeChat || a.activeSideTabKind() != sideTabChat || a.showingAllDevices():
		return false
	}
	d := a.chosenDevice()
	return d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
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
		to.waits()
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

// pickAndSendFiles asks for files and sends them, logging them in 会话.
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
			if !a.chatOnScreen() {
				a.pendingToast = fmt.Sprintf(tr("正在发送 %d 个文件到电脑…"), len(paths))
			}
		})
	}()
}

// sendChatFiles sends files to the computer's 下载/SnowRemote, or a phone, one chat item each.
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
		if filepath.Dir(p) != a.outboxDir() {
			it.from = p
		}
		if isPictureName(p) && st.Size() < 30<<20 {
			it.image, it.thumb = loadPicture(p)
		}
		switch {
		case a.chatAway(to):
			it.state, it.path = chatQueued, p
			a.addChat(it)
			to.waits()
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
	outbox := a.outboxDir()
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

// renderChatToolbar is 会话's bar: multi-select and emptying it.
func (a *App) renderChatToolbar(c *ui.Context) {
	to := a.computerChat()
	if len(a.chatOf(to.id)) == 0 {
		return
	}
	if barIcon(c, "chat-select", "checklist", svgCheck, tr("多选"), a.chatSelecting).Clicked() {
		a.chatSelecting = !a.chatSelecting
		a.chatSelected = nil
	}
	if barIcon(c, "chat-clear", "trash", svgTrash, tr("清空会话"), false).Clicked() {
		a.askClearChat([]string{to.id})
	}
}

// renderMacChat is a computer's 会话.
func (a *App) renderMacChat(c *ui.Context) {
	to := a.computerChat()
	if !a.chatAway(to) {
		a.chatUnread = 0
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
	a.chatSelecting = false
	a.chatSelected = nil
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
	if inPanel := to.panel > 0; inPanel != a.chatPanel { // laid out anew: the place in it means nothing there
		a.chatPanel = inPanel
		a.chatScroll = ui.ScrollState{Y: math.MaxFloat32}
	}
	q, pad := queryOf(a.chatQuery), float32(24)
	if to.panel > 0 {
		q, pad = "", 14 // the search is the page's
	}
	items := slices.DeleteFunc(a.messagesWith(to.ids), func(it chatItem) bool { return !nameMatches(it.text+" "+it.name, q) })
	coming := a.receivingFrom(to.ids...)
	area := ui.Column(c.Key("chat-area")).Grow(1).Basis(0).FillWidth()
	if files := area.DroppedFiles(); len(files) > 0 {
		a.sendChatFiles(to, files)
	}
	area.Children(func() {
		if len(items)+len(coming) == 0 {
			ui.Column(c).Grow(1).Basis(0).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(0, pad+4).Gap(8).Children(func() {
				sf(c, "bubble.left.and.text.bubble.right", svgChat, 28).Color(t.TextMuted)
				if q != "" {
					ui.Text(c, tr("没有符合的消息")).FontSize(13).TextColor(t.TextMuted)
					return
				}
				title, text := tr("和这台电脑互传文字、图片和文件"), tr("把文件拖到这里")
				if to.phone {
					title, text = tr("和这台手机互传文字、图片和文件"), tr("把文件拖到这里")
				}
				if to.panel > 0 {
					title = tr("互传文字、图片和文件")
				}
				ui.Text(c, title).FontSize(14).FontWeight(600).TextAlign(ui.Center)
				ui.Text(c, text).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
			})
		} else {
			if a.chatScroll.Y >= a.chatScroll.MaxY { // at the end: follow what arrives
				a.chatScroll.Y = math.MaxFloat32
			}
			ui.Scroll(c.Key("chat-scroll")).Grow(1).Basis(0).FillWidth().TrackScroll(&a.chatScroll).Children(func() {
				ui.Column(c).FillWidth().Padding(18, pad, 18, pad).Gap(14).Children(func() {
					var last time.Time
					for _, it := range items {
						if it.at.Sub(last) > 10*time.Minute {
							ui.Text(c, shortWhen(it.at)).FontSize(11).TextColor(t.TextMuted).AlignSelf(ui.Center)
						}
						last = it.at
						a.renderChatItem(c, it, to)
					}
					for _, f := range coming {
						ui.Row(c.Key("chat-in-" + f.UploadID)).FillWidth().Children(func() {
							chatFileCard(c, to.fits(300), filepath.Base(f.Path), receivingText(f), true)
						})
					}
				})
			})
		}
		if a.chatSelecting {
			a.renderChatSelectBar(c, to, items)
		} else {
			a.renderChatComposer(c, to)
		}
	})
}

func (a *App) toggleChatSelect(id int) {
	if a.chatSelected == nil {
		a.chatSelected = map[int]bool{}
	}
	if a.chatSelected[id] {
		delete(a.chatSelected, id)
	} else {
		a.chatSelected[id] = true
	}
}

func (a *App) renderChatSelectBar(c *ui.Context, to chatTo, items []chatItem) {
	t := c.Theme()
	ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(t.Text.Alpha(0.1))
	selectable := 0
	picked := 0
	for _, it := range items {
		if it.state == chatSending {
			continue
		}
		selectable++
		if a.chatSelected[it.id] {
			picked++
		}
	}
	allPicked := selectable > 0 && picked == selectable
	ui.Row(c.Key("chat-select-bar")).FillWidth().Padding(10, 14).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		allLabel := tr("全选")
		if allPicked {
			allLabel = tr("全不选")
		}
		if macButton(c.Key("chat-sel-all"), allLabel, false).Disabled(selectable == 0).Clicked() {
			if allPicked {
				a.chatSelected = nil
			} else {
				a.chatSelected = map[int]bool{}
				for _, it := range items {
					if it.state != chatSending {
						a.chatSelected[it.id] = true
					}
				}
			}
		}
		if picked > 0 {
			ui.Textf(c, tr("已选 %d 条"), picked).FontSize(12).TextColor(t.TextMuted).SingleLine()
		}
		ui.Spacer(c)
		if macButton(c.Key("chat-sel-clear"), tr("清空"), false).Disabled(len(items) == 0).Clicked() {
			a.askClearChat(to.ids)
		}
		if macButton(c.Key("chat-sel-cancel"), tr("取消"), false).Clicked() {
			a.chatSelecting = false
			a.chatSelected = nil
		}
		if picked > 0 {
			if dangerButton(c, "chat-sel-del", tr("删除")) {
				ids := map[int]bool{}
				for id := range a.chatSelected {
					ids[id] = true
				}
				a.chatDelAsk = chatDelete{open: true, ids: ids}
			}
		} else {
			macButton(c.Key("chat-sel-del-off"), tr("删除"), false).Disabled(true)
		}
	})
}

// fits is the width something w wide on the page gets, less in the panel of the 主页.
func (to chatTo) fits(w float32) float32 {
	if to.panel > 0 {
		return min(w, (to.panel-28)*0.9)
	}
	return w
}

// chatFileCard is a file in the conversation, with a spinner while it is on its way.
func chatFileCard(c *ui.Context, w float32, name, sub string, busy bool) {
	t := c.Theme()
	ui.Row(c).Width(w).Padding(10, 12).Gap(12).Radius(14).AlignItems(ui.Center).Background(t.Text.Alpha(0.08)).Children(func() {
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

func (a *App) renderChatItem(c *ui.Context, it chatItem, to chatTo) {
	t, phone := c.Theme(), to.phone
	mine := it.kind != chatClip && it.kind != chatGot
	row := ui.Row(c.Key(fmt.Sprintf("chat-%d", it.id))).FillWidth()
	row.Transition(shownMotion(c, chatArrives))
	row.ContextMenu(func(m *ui.Menu) { a.chatItemMenu(c, m, it) })
	// Copying shows under the pointer only: a button under each message is most of what one sees.
	seen := float32(0)
	if row.Hovered() || row.FocusWithin() {
		seen = 1
	}
	seen = row.AnimateTo("copy", seen, ui.Animation{Duration: 120 * time.Millisecond, NonMotion: true})
	row.Children(func() {
		if a.chatSelecting {
			picked := a.chatSelected[it.id]
			sym, col := "circle", t.TextMuted.Alpha(0.7)
			if picked {
				sym, col = "checkmark.circle.fill", macAccent(t)
			}
			btn := ui.ButtonBase(c.Key(fmt.Sprintf("chat-tick-%d", it.id))).Size(26, 26).Radius(13).Center().Shrink(0).
				AlignSelf(ui.Center).Disabled(it.state == chatSending).Label(tr("选择")).FocusRing(false)
			btn.Children(func() {
				sf(c, sym, svgCheck, 16).Color(col)
			})
			if btn.Clicked() {
				a.toggleChatSelect(it.id)
			}
		}
		if mine {
			ui.Spacer(c)
		}
		if !a.chatSelecting && mine && it.state != chatSending {
			if barIcon(c, fmt.Sprintf("chat-del-m-%d", it.id), "trash", svgTrash, tr("删除"), false).Opacity(seen).AlignSelf(ui.Center).Clicked() {
				a.chatDelAsk = chatDelete{open: true, id: it.id}
			}
		}
		if it.state == chatQueued { // it can still be taken back
			if barIcon(c, fmt.Sprintf("chat-drop-%d", it.id), "xmark", svgClose, tr("取消发送"), false).AlignSelf(ui.Center).Clicked() {
				a.dropQueued(it.id)
			}
		}
		ui.Column(c).MaxWidth(to.fits(440)).Shrink(1).MinWidth(0).Gap(4).AlignItems(map[bool]ui.Align{true: ui.End, false: ui.Start}[mine]).Children(func() {
			switch it.kind {
			case chatClip:
				ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Padding(9, 13).Radius(14).Shrink(1).MinWidth(0).Background(t.Text.Alpha(0.08)).Children(func() {
						text := ui.Text(c, it.text).FontSize(13).Selectable()
						if !phone {
							text.FontSize(12.5).Font("monospace")
						}
					})
					if !a.chatSelecting {
						if barIcon(c, fmt.Sprintf("chat-cp-%d", it.id), "doc.on.doc", svgClipboard, tr("拷贝"), false).Opacity(seen).Clicked() {
							a.copyChatText(c, it)
						}
						if it.state != chatSending && barIcon(c, fmt.Sprintf("chat-del-c-%d", it.id), "trash", svgTrash, tr("删除"), false).Opacity(seen).Clicked() {
							a.chatDelAsk = chatDelete{open: true, id: it.id}
						}
					}
				})
			case chatText:
				ui.Box(c).Padding(9, 13).Radius(14).Background(macAccent(t)).Children(func() {
					ui.Text(c, it.text).FontSize(13).TextColor(ui.RGB(255, 255, 255)).Selectable()
				})
				if st := chatStatus(it, ""); st != "" {
					ui.Text(c, st).FontSize(11).TextColor(chatStatusColor(t, it))
				}
			case chatFile, chatGot:
				if it.image != nil {
					w, h := pictureSize(it.image.Size())
					if most := to.fits(w); most < w {
						w, h = most, h*most/w
					}
					ui.Image(c.Key(fmt.Sprintf("chat-pic-%d", it.id)), it.image).Fit(ui.Cover).Size(w, h).Radius(12).Label(it.name)
				} else {
					chatFileCard(c, to.fits(300), it.name, humanSize(it.size), it.state == chatSending)
				}
				where := tr("已保存至电脑的 下载/SnowRemote")
				switch {
				case phone:
					where = tr("已发到手机")
				case it.saved != "":
					where = tr("已保存至电脑：") + shortHomePath(it.saved)
				}
				copyLink := func() {
					if it.image == nil {
						return
					}
					ui.Box(c).Opacity(seen).Shrink(0).Children(func() {
						if macLink(c, fmt.Sprintf("chat-pic-cp-%d", it.id), tr("拷贝")) {
							a.copyPicture(c.Services(), it)
						}
					})
				}
				if it.kind == chatGot {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tr("已存到「下载」")).FontSize(11).TextColor(t.TextMuted)
						if macLink(c, fmt.Sprintf("chat-show-%d", it.id), tr("在文件夹中显示")) {
							if fileThere(it.saved) {
								mygo.Shell.ShowItemInFolder(it.saved)
							} else {
								c.Toast(tr("原文件已被移动或删除"))
							}
						}
						copyLink()
					})
					return
				}
				if to.panel > 0 && it.saved != "" {
					where = tr("已保存至电脑")
				}
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					copyLink() // on the inside: unseen, it leaves no gap at the edge
					ui.Text(c, chatStatus(it, where)).FontSize(11).TextColor(chatStatusColor(t, it)).SingleLine().TruncateMiddle().Shrink(1).MinWidth(0)
				})
			}
		})
	})
}

// chatArrives is how a message comes in, and how one deleted goes.
var chatArrives = ui.ElementTransition{Animation: &ui.Animation{Spring: ui.SpringOptions{Duration: 320 * time.Millisecond}}, Position: true,
	Enter: &ui.Motion{Y: 14, Scale: 0.97}, Exit: &ui.Motion{Scale: 0.97}, ExitDuration: 140 * time.Millisecond}

func (a *App) copyChatText(c *ui.Context, it chatItem) {
	c.WriteClipboard(it.text)
	a.chatLast = it.text
	c.Toast(tr("已拷贝"))
}

// chatItemMenu is a message's right click.
func (a *App) chatItemMenu(c *ui.Context, m *ui.Menu, it chatItem) {
	switch {
	case it.image != nil:
		if m.Item(tr("拷贝图片")).Chosen() {
			a.copyPicture(c.Services(), it)
		}
	case it.text != "":
		if m.Item(tr("拷贝")).Chosen() {
			a.copyChatText(c, it)
		}
	}
	m.Separator()
	if m.Item(tr("多选…")).Disabled(it.state == chatSending).Chosen() {
		a.chatSelecting = true
		a.chatSelected = map[int]bool{it.id: true}
	}
	if m.Item(tr("删除…")).Disabled(it.state == chatSending).Chosen() {
		a.chatDelAsk = chatDelete{open: true, id: it.id}
	}
	if m.Item(tr("清空会话…")).Chosen() {
		a.askClearChat([]string{it.hostID})
	}
}

// chatDelete is what is asked about before it goes: a message, several selected ones, or all with hosts.
type chatDelete struct {
	open  bool
	id    int
	ids   map[int]bool
	hosts []string
}

func (a *App) askClearChat(hosts []string) { a.chatDelAsk = chatDelete{open: true, hosts: hosts} }

func (a *App) renderChatDeleteSheet(c *ui.Context) {
	ask := &a.chatDelAsk
	title, text := tr("删除这条消息？"), tr("仅从这台 Mac 删除，操作不可恢复。已发送的文件不受影响。")
	if len(ask.ids) > 0 {
		title = fmt.Sprintf(tr("删除这 %d 条消息？"), len(ask.ids))
	} else if len(ask.hosts) > 0 {
		title, text = tr("清空会话？"), tr("仅清空这台 Mac 上的会话记录，待发送的消息也将一并删除且不可恢复。已发送的文件不受影响。")
	}
	macDialog(c, &ask.open, title, text, func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if macButton(c.Key("chatdel-cancel"), tr("取消"), false).Clicked() {
				ask.open = false
			}
			if dangerButton(c, "chatdel-go", tr("删除")) {
				ask.open = false
				a.deleteChat(func(it chatItem) bool {
					return it.id == ask.id || ask.ids[it.id] || slices.Contains(ask.hosts, it.hostID)
				})
				if len(ask.ids) > 0 || len(ask.hosts) > 0 {
					a.chatSelecting = false
					a.chatSelected = nil
				}
			}
		})
	})
}

func chatStatus(it chatItem, done string) string {
	switch it.state {
	case chatSending:
		return tr("正在发送…")
	case chatQueued:
		return tr("待上线后发送")
	case chatFailed:
		return tr("发送失败：") + it.err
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
	if len(parts) == 3 && (parts[1] == "Users" || parts[1] == "home") && parts[2] != "" {
		return "~"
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

// renderChatComposer is the box at the bottom: attach, type or paste, send.
func (a *App) renderChatComposer(c *ui.Context, to chatTo) {
	t := c.Theme()
	if to.panel == 0 {
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(t.Text.Alpha(0.1))
	}
	a.renderPasted(c, to)
	// Keyed: the pictures coming and going over it would take the focus from the box.
	row := ui.Row(c.Key("chat-composer")).FillWidth().Padding(12, 16, 14, 16).Gap(6).AlignItems(ui.Center).Shrink(0)
	if to.panel > 0 {
		row.Padding(8, 10, 10, 8).Gap(2)
	}
	row.Children(func() {
		if barIcon(c, "chat-attach", "plus", svgPlus, tr("发送文件或图片"), false).Clicked() {
			a.pickAndSendFiles(to)
		}
		label := tr("发给电脑的文字")
		if to.phone {
			label = tr("发给手机的文字")
		}
		hint := tr("输入消息，或拖入文件发送")
		switch {
		case a.chatAway(to) && to.reach == nil:
			if hint = tr("输入离线消息，设备上线后自动发送"); to.panel > 0 {
				hint = tr("待上线后发送")
			}
		case to.panel > 0:
			hint = tr("输入文字或粘贴图片")
		}
		svc := c.Services()
		in := ui.TextInput(c.Key("chat-input"), &a.chatDraft).
			Placeholder(hint).Label(label).
			Height(32).Radius(9).Padding(0, 12).Grow(1).MinWidth(0).FontSize(13).
			Background(t.Text.Alpha(0.04)).Border(0.5, t.Text.Alpha(0.16)).
			OnPaste(func(text string) bool { return a.takePaste(svc, to, text) })
		if to.panel > 0 {
			in.Radius(16).Margin(0, 4)
		}
		ready := strings.TrimSpace(a.chatDraft) != "" || len(a.chatPasted[to.id]) > 0
		send := false
		if to.panel > 0 {
			b := ui.ButtonBase(c.Key("chat-send")).Size(28, 28).Radius(14).Shrink(0).Center().Label(tr("发送")).Tooltip(tr("发送")).FocusRing(false)
			ink := t.Text.Alpha(0.45)
			if b.Background(t.Text.Alpha(0.1)); ready {
				b.Background(macAccent(t))
				ink = ui.RGB(255, 255, 255)
			}
			b.Children(func() { sf(c, "arrow.up", svgArrowUp, 13).Color(ink) })
			send = b.Clicked()
		} else {
			kind := ""
			if ready {
				kind = "blue"
			}
			send = barButton(c, "chat-send", "", nil, tr("发送"), kind).Clicked()
		}
		if (send || in.Submitted()) && ready {
			a.sendPasted(to)
			a.sendChatText(to, a.chatDraft)
			a.chatDraft = ""
		}
	})
}
