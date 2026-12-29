package uiapp

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - 聊天
//
// Everything that goes between this Mac and the connected computer, as a conversation: text typed
// here lands on the computer's clipboard; files and pictures (picked, dropped, or copied here) are
// saved in its 下载/AnyRemote; what the computer copies arrives here, ready to copy. The 同步剪贴板
// switch in the bar is the same setting as 粘贴时自动同步本机剪贴板.

type chatKind int

const (
	chatText chatKind = iota // text sent from here to the computer's clipboard
	chatClip                 // the computer's clipboard, arrived here
	chatFile                 // a file or picture sent from here
)

type chatState int

const (
	chatSending chatState = iota
	chatDone
	chatFailed
)

type chatItem struct {
	id     int
	hostID string
	kind   chatKind
	text   string
	name   string
	size   int64
	saved  string // where the computer put a file
	image  *ui.Bitmap
	imgPNG []byte // PNG bytes when kind == chatClip is an image
	state  chatState
	err    string
	at     time.Time
}

type macChatState struct {
	chatItems         []chatItem
	chatSeq           int
	chatUnread        int
	chatDraft         string
	chatLast          string   // the last text either side put on a clipboard, so an echo isn't shown twice
	chatLastImgHash   [32]byte // sha256 of the last clipboard image seen or sent
	chatScroll        ui.ScrollState
	chatDrawerOpen    bool
	chatDrawerTouched bool
	chatDrawerScroll  ui.ScrollState
}

const chatDrawerWidth = 304

// chatDrawerVisible reports whether the collapsible clipboard & transfer drawer is currently open.
func (a *App) chatDrawerVisible() bool {
	return a.chatDrawerOpen && a.conn != nil && a.mode != modeWindowStream && a.page == navDevices
}

// latestRemoteClip returns the most recent clipboard item received from the connected host.
func (a *App) latestRemoteClip(host string) (chatItem, bool) {
	for i := len(a.chatItems) - 1; i >= 0; i-- {
		it := a.chatItems[i]
		if it.hostID == host && it.kind == chatClip {
			return it, true
		}
	}
	return chatItem{}, false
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

func (a *App) addChat(it chatItem) int {
	a.chatSeq++
	it.id = a.chatSeq
	if it.hostID == "" {
		it.hostID = a.chatHost()
	}
	it.at = time.Now()
	a.chatItems = append(a.chatItems, it)
	if len(a.chatItems) > 200 {
		a.chatItems = a.chatItems[len(a.chatItems)-200:]
	}
	return it.id
}

func (a *App) updateChat(id int, fn func(*chatItem)) {
	for i := range a.chatItems {
		if a.chatItems[i].id == id {
			fn(&a.chatItems[i])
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

// sendChatClipboardImage puts a PNG image on the computer's clipboard and logs it in 聊天.
func (a *App) sendChatClipboardImage(pngData []byte) {
	conn := a.conn
	if conn == nil || len(pngData) == 0 {
		return
	}
	a.noteOwnClipboardImage(pngData)
	var bmp *ui.Bitmap
	if img, _, err := image.Decode(bytes.NewReader(pngData)); err == nil {
		bmp = ui.NewBitmap(img)
	}
	id := a.addChat(chatItem{
		kind:   chatText,
		image:  bmp,
		imgPNG: append([]byte(nil), pngData...),
		state:  chatSending,
	})
	raw := append([]byte(nil), pngData...)
	go func() {
		err := conn.SyncClipboardImage(raw)
		a.runUI(func() {
			a.updateChat(id, func(it *chatItem) {
				if err != nil {
					it.state, it.err = chatFailed, err.Error()
				} else {
					it.state = chatDone
				}
			})
		})
	}()
}

// sendChatText puts text on the computer's clipboard.
func (a *App) sendChatText(text string) {
	if a.conn == nil || strings.TrimSpace(text) == "" {
		return
	}
	a.chatLast = text
	id := a.addChat(chatItem{kind: chatText, text: text})
	err := a.conn.SyncClipboard(text)
	a.updateChat(id, func(it *chatItem) {
		if err != nil {
			it.state, it.err = chatFailed, err.Error()
		} else {
			it.state = chatDone
		}
	})
}

// clipboardHasImageOrFiles reports whether the local clipboard holds an image or files (without plain text)
// so ⌘V in the chat area pastes them directly without intercepting normal text paste in TextInput.
func clipboardHasImageOrFiles(c *ui.Context) bool {
	var hasMedia, hasText bool
	for _, f := range c.Services().ClipboardFormats() {
		switch f {
		case transfer.PNG, transfer.FileList:
			hasMedia = true
		case transfer.Text:
			hasText = true
		}
	}
	return hasMedia && !hasText
}

// bindChatPasteShortcut lets ⌘V (or Ctrl+V) paste clipboard images or files directly into 聊天.
func (a *App) bindChatPasteShortcut(c *ui.Context) {
	if a.conn == nil || !clipboardHasImageOrFiles(c) {
		return
	}
	c.OnShortcut(ui.Cmd, ui.KeyV, func() { a.sendChatClipboard(c) })
	c.OnShortcut(ui.Ctrl, ui.KeyV, func() { a.sendChatClipboard(c) })
}

// sendChatClipboard sends what is copied on this Mac: files as files, a picture as a PNG, text as text.
func (a *App) sendChatClipboard(c *ui.Context) {
	if a.conn == nil {
		return
	}
	data := c.Services().ReadClipboardData(transfer.FileList, transfer.PNG, transfer.Text)
	if files, err := data.Files(); err == nil && len(files) > 0 {
		a.sendChatFiles(files)
		return
	}
	if b, err := data.Read(transfer.PNG); err == nil && len(b) > 0 {
		if len(b) <= protocol.MaxClipboardImage {
			a.sendChatClipboardImage(b)
			return
		}
		dir, err := os.MkdirTemp("", "anyremote-clip-")
		if err == nil {
			p := filepath.Join(dir, fmt.Sprintf(tr("剪贴板图片 %s.png"), time.Now().Format("150405")))
			if os.WriteFile(p, b, 0o600) == nil {
				a.sendChatFiles([]string{p})
				return
			}
		}
	}
	if text := c.Services().ReadClipboard(); text != "" {
		a.sendChatText(text)
		return
	}
	c.Toast(tr("本机剪贴板是空的"))
}

// pickAndSendFiles asks for files and sends them, logging them in 聊天.
func (a *App) pickAndSendFiles() {
	if a.conn == nil {
		return
	}
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       tr("发送文件到电脑"),
			ButtonLabel: tr("发送"),
			Multiple:    true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.runUI(func() {
			a.sendChatFiles(paths)
			if !(a.page == navChat && a.mode != modeWindowStream) {
				a.pendingToast = fmt.Sprintf(tr("正在发送 %d 个文件到电脑…"), len(paths))
			}
		})
	}()
}

// sendChatFiles sends files to the computer's 下载/AnyRemote, one chat item each.
func (a *App) sendChatFiles(paths []string) {
	conn := a.conn
	if conn == nil {
		return
	}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		it := chatItem{kind: chatFile, name: filepath.Base(p), size: st.Size()}
		if isPictureName(p) && st.Size() < 30<<20 {
			it.image = loadPictureBitmap(p)
		}
		id := a.addChat(it)
		p := p
		go func() {
			f, err := os.Open(p)
			if err != nil {
				a.runUI(func() { a.updateChat(id, func(it *chatItem) { it.state, it.err = chatFailed, err.Error() }) })
				return
			}
			defer f.Close()
			res, err := conn.SendFile(fmt.Sprintf("c-%d-%d", id, time.Now().UnixNano()), filepath.Base(p), f, st.Size(), 0, false)
			a.runUI(func() {
				a.updateChat(id, func(it *chatItem) {
					switch {
					case err != nil:
						it.state, it.err = chatFailed, err.Error()
					case !res.OK && res.Error != "":
						it.state, it.err = chatFailed, res.Error
					default:
						it.state, it.saved = chatDone, res.Path
					}
				})
			})
		}()
	}
}

func isPictureName(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif":
		return true
	}
	return false
}

func loadPictureBitmap(p string) *ui.Bitmap {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	return ui.NewBitmap(img)
}

// renderChatToolbar is 聊天's bar: whether system clipboards sync in the background.
func (a *App) renderChatToolbar(c *ui.Context) {
	t := c.Theme()
	ui.Text(c, tr("同步剪贴板")).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)
	on := a.settings.AutoClipboardSync
	if macSwitch(c.Key("chat-sync"), &on).Label(tr("同步剪贴板")).Tooltip(tr("电脑复制的文字和图片自动同步到这台 Mac 的剪贴板，粘贴到远程窗口时先发本机的剪贴板")).Changed() {
		a.settings.AutoClipboardSync = on
		a.saveSettings()
	}
}

// renderMacChat is 聊天: the conversation, and the box to send from.
func (a *App) renderMacChat(c *ui.Context) {
	t := c.Theme()
	a.chatUnread = 0
	host := a.chatHost()
	var items []chatItem
	for _, it := range a.chatItems {
		if it.hostID == host {
			items = append(items, it)
		}
	}
	area := ui.Column(c.Key("chat-area")).Grow(1).Basis(0).FillWidth().Margin(0, 8, 8, 8).Radius(12).Clip().Background(t.Text.Alpha(0.025))
	if files := area.DroppedFiles(); len(files) > 0 {
		a.sendChatFiles(files)
	}
	area.Children(func() {
		a.bindChatPasteShortcut(c)
		if len(items) == 0 {
			ui.Column(c).Grow(1).Basis(0).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(0, 40).Gap(8).Children(func() {
				sf(c, "bubble.left.and.text.bubble.right", svgChat, 28).Color(t.TextMuted)
				ui.Text(c, tr("和这台电脑互传文字、图片和文件")).FontSize(14).FontWeight(600)
				ui.Text(c, tr("把文件拖到这里，或用下面的按钮主动发送文字、图片与文件。")).FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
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
							ui.Text(c, it.at.Format("15:04")).FontSize(11).TextColor(t.TextMuted).AlignSelf(ui.Center)
						}
						last = it.at
						a.renderChatItem(c, it)
					}
				})
			})
		}
		a.renderChatComposer(c)
	})
}

func (a *App) renderChatItem(c *ui.Context, it chatItem) {
	t := c.Theme()
	mine := it.kind != chatClip
	ui.Row(c.Key(fmt.Sprintf("chat-%d", it.id))).FillWidth().Children(func() {
		if mine {
			ui.Spacer(c)
		}
		ui.Column(c).MaxWidth(440).Shrink(1).MinWidth(0).Gap(4).AlignItems(map[bool]ui.Align{true: ui.End, false: ui.Start}[mine]).Children(func() {
			switch it.kind {
			case chatClip:
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					sf(c, "doc.on.clipboard", svgClipboard, 11).Color(t.TextMuted)
					ui.Text(c, a.hostDisplayName()+tr(" 的剪贴板")).FontSize(11).TextColor(t.TextMuted)
				})
				if it.image != nil {
					ui.Image(c, it.image).Fit(ui.Cover).Size(240, 150).Radius(12).Label(tr("剪贴板图片"))
				} else {
					ui.Box(c).Padding(9, 13).Radius(14).Background(t.Text.Alpha(0.08)).Children(func() {
						ui.Text(c, it.text).FontSize(12.5).Font("monospace").Selectable()
					})
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					if macButton(c.Key(fmt.Sprintf("chat-cp-%d", it.id)), tr("拷贝"), false).Height(24).Clicked() {
						if len(it.imgPNG) > 0 {
							c.Services().WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, it.imgPNG))))
							a.noteOwnClipboardImage(it.imgPNG)
						} else {
							c.WriteClipboard(it.text)
							a.chatLast = it.text
						}
						c.Toast(tr("已拷贝"))
					}
					if a.settings.AutoClipboardSync {
						ui.Text(c, tr("已放到这台 Mac 的剪贴板")).FontSize(11).TextColor(t.TextMuted)
					}
				})
			case chatText:
				if it.image != nil {
					ui.Image(c, it.image).Fit(ui.Cover).Size(240, 150).Radius(12).Label(tr("剪贴板图片"))
				} else {
					ui.Box(c).Padding(9, 13).Radius(14).Background(macAccent(t)).Children(func() {
						ui.Text(c, it.text).FontSize(13).TextColor(ui.RGB(255, 255, 255)).Selectable()
					})
				}
				ui.Text(c, chatStatus(it, tr("已放到电脑的剪贴板"))).FontSize(11).TextColor(chatStatusColor(t, it))
			case chatFile:
				if it.image != nil {
					ui.Image(c, it.image).Fit(ui.Cover).Size(240, 150).Radius(12).Label(it.name)
				} else {
					ui.Row(c).Width(300).Padding(10, 12).Gap(12).Radius(14).AlignItems(ui.Center).Background(t.Text.Alpha(0.08)).Children(func() {
						ui.Box(c).Size(34, 40).Radius(5).Shrink(0).Center().Background(macAccent(t).Alpha(0.16)).Children(func() {
							ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(it.name), "."))
							if len(ext) > 4 {
								ext = ext[:4]
							}
							ui.Text(c, ext).FontSize(9).FontWeight(700).TextColor(macAccent(t))
						})
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
							ui.Text(c, it.name).FontSize(13).FontWeight(500).SingleLine().TruncateMiddle()
							ui.Text(c, humanSize(it.size)).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum")
						})
						if it.state == chatSending {
							ui.Spinner(c).Size(14, 14)
						}
					})
				}
				where := tr("已存到电脑的 下载/AnyRemote")
				if it.saved != "" {
					where = tr("已存到电脑：") + shortHomePath(it.saved)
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
	case chatFailed:
		return tr("没发出去：") + it.err
	}
	return done
}

func chatStatusColor(t *ui.Theme, it chatItem) ui.Color {
	if it.state == chatFailed {
		return t.Danger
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
func (a *App) renderChatComposer(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).FillWidth().Padding(10, 14, 12, 14).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
		attach := ui.ButtonBase(c.Key("chat-attach")).Size(32, 32).Radius(16).Shrink(0).Center().Label(tr("发送文件或图片")).Tooltip(tr("发送文件或图片")).FocusRing(false)
		attach.Background(map[bool]ui.Color{true: t.Text.Alpha(0.14), false: t.Text.Alpha(0.08)}[attach.Hovered()])
		attach.Children(func() { sf(c, "plus", svgPlus, 14).Color(t.Text.Alpha(0.8)) })
		if attach.Clicked() {
			a.pickAndSendFiles()
		}
		clip := ui.ButtonBase(c.Key("chat-clip")).Height(32).Padding(0, 12).Radius(16).Shrink(0).Gap(6).AlignItems(ui.Center).
			Label(tr("发送剪贴板")).Tooltip(tr("把这台 Mac 复制的文字、图片或文件发到电脑")).FocusRing(false)
		clip.Background(map[bool]ui.Color{true: t.Text.Alpha(0.14), false: t.Text.Alpha(0.08)}[clip.Hovered()])
		clip.Children(func() {
			sf(c, "doc.on.clipboard", svgClipboard, 12).Color(t.Text.Alpha(0.8))
			ui.Text(c, tr("发送剪贴板")).FontSize(12.5).TextColor(t.Text.Alpha(0.85)).SingleLine()
		})
		if clip.Clicked() {
			a.sendChatClipboard(c)
		}
		in := ui.TextInput(c.Key("chat-input"), &a.chatDraft).
			Placeholder(tr("文字会放到电脑的剪贴板；也可以把文件拖进来")).Label(tr("发给电脑的文字")).
			Height(32).Radius(16).Padding(0, 14).Grow(1).MinWidth(0).FontSize(13).
			Background(t.Text.Alpha(0.04)).Border(0.5, t.Text.Alpha(0.16))
		ready := strings.TrimSpace(a.chatDraft) != ""
		send := ui.ButtonBase(c.Key("chat-send")).Size(32, 32).Radius(16).Shrink(0).Center().Label(tr("发送")).FocusRing(false)
		bg := t.Text.Alpha(0.1)
		if ready {
			bg = macAccent(t)
		}
		send.Background(bg)
		send.Children(func() { sf(c, "arrow.up", svgUpload, 14).Color(ui.RGB(255, 255, 255)) })
		if (send.Clicked() || in.Submitted()) && ready {
			a.sendChatText(a.chatDraft)
			a.chatDraft = ""
		}
	})
}

// renderChatDrawerToggle draws the top-bar button that opens or collapses the right 传输与剪贴板 drawer.
func (a *App) renderChatDrawerToggle(c *ui.Context, key string, open bool) bool {
	t := c.Theme()
	label := tr("传输与剪贴板")
	b := ui.ButtonBase(c.Key(key)).Height(30).Padding(0, 11).Radius(8).Gap(6).Shrink(0).
		AlignItems(ui.Center).Label(label).Tooltip(label).Selected(open).FocusRing(false)
	bg := t.Text.Alpha(0.055)
	fg := t.Text.Alpha(0.86)
	border := t.Text.Alpha(0.10)
	if t.Dark {
		bg = ui.RGBA(255, 255, 255, 0.065)
	}
	if open {
		accent := macAccent(t)
		bg = accent.Alpha(0.15)
		fg = accent
		border = accent.Alpha(0.32)
	} else if b.Hovered() {
		bg = t.Text.Alpha(0.095)
	}
	b.Background(b.AnimateColor("drawer-btn-bg", bg, ui.Animation{Duration: 110 * time.Millisecond})).Border(0.5, border)
	b.Children(func() {
		sf(c, "bubble.left.and.text.bubble.right", svgChat, 12.5).Color(fg)
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(fg).SingleLine()
		if !open && a.chatUnread > 0 {
			ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(t.Danger)
		}
	})
	return b.Clicked()
}

// renderChatDrawer renders the collapsible right panel: pinned deduplicated computer clipboard on
// top, clean transfer timeline in the middle, and compact pill composer at the bottom.
func (a *App) renderChatDrawer(c *ui.Context, connected bool, onExpand func()) {
	t := c.Theme()
	a.chatUnread = 0

	host := a.chatHost()
	var history []chatItem
	for _, it := range a.chatItems {
		if it.hostID != host {
			continue
		}
		history = append(history, it)
	}

	panelBg := ui.Hex("#F7F7F9")
	cardBg := ui.Hex("#FFFFFF")
	borderCol := ui.RGBA(0, 0, 0, 0.08)
	if t.Dark {
		panelBg = ui.Hex("#14151B")
		cardBg = ui.RGBA(255, 255, 255, 0.045)
		borderCol = ui.RGBA(255, 255, 255, 0.08)
	}

	drawer := ui.Column(c.Key("chat-drawer")).Width(chatDrawerWidth).Shrink(0).FillHeight().
		Background(panelBg).Border(0.5, borderCol)
	if connected {
		if files := drawer.DroppedFiles(); len(files) > 0 {
			a.sendChatFiles(files)
		}
	}
	drawer.Children(func() {
		if connected {
			a.bindChatPasteShortcut(c)
		}
		// 1. Drawer Header
		ui.Row(c).FillWidth().Height(44).Padding(0, 12, 0, 14).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Text(c, tr("传输与剪贴板")).FontSize(13).FontWeight(600).SingleLine()
			ui.Spacer(c)
			exp := ui.ButtonBase(c.Key("drawer-expand")).Size(26, 26).Radius(6).Center().
				Label(tr("展开会话")).Tooltip(tr("展开完整会话")).FocusRing(false)
			if exp.Hovered() {
				exp.Background(t.Text.Alpha(0.08))
			}
			exp.Children(func() { sf(c, "arrow.up.left.and.arrow.down.right", svgFit, 12).Color(t.TextMuted) })
			if exp.Clicked() && onExpand != nil {
				onExpand()
			}

			cls := ui.ButtonBase(c.Key("drawer-close")).Size(26, 26).Radius(6).Center().
				Label(tr("收起侧栏")).Tooltip(tr("收起侧栏")).FocusRing(false)
			if cls.Hovered() {
				cls.Background(t.Text.Alpha(0.08))
			}
			cls.Children(func() { sf(c, "xmark", svgClose, 12).Color(t.TextMuted) })
			if cls.Clicked() {
				a.chatDrawerOpen = false
				a.chatDrawerTouched = true
			}
		})
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(borderCol)

		// 2. Clean Transfer Timeline
		if len(history) == 0 {
			ui.Column(c).Grow(1).Basis(0).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(0, 22).Gap(6).Children(func() {
				sf(c, "arrow.up.arrow.down", svgArrows, 20).Color(t.Text.Alpha(0.28))
				ui.Text(c, tr("暂无传输记录")).FontSize(12.5).FontWeight(500).TextColor(t.TextMuted)
				ui.Text(c, tr("发送文字到剪贴板，或直接拖入图片与文件")).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center)
			})
		} else {
			if a.chatDrawerScroll.Y >= a.chatDrawerScroll.MaxY {
				a.chatDrawerScroll.Y = math.MaxFloat32
			}
			ui.Scroll(c.Key("drawer-scroll")).Grow(1).Basis(0).FillWidth().TrackScroll(&a.chatDrawerScroll).Children(func() {
				ui.Column(c).FillWidth().Padding(12, 12, 12, 12).Gap(12).Children(func() {
					var last time.Time
					for _, it := range history {
						if it.at.Sub(last) > 10*time.Minute {
							ui.Text(c, it.at.Format("15:04")).FontSize(11).TextColor(t.TextMuted).AlignSelf(ui.Center)
						}
						last = it.at
						a.renderDrawerItem(c, it, cardBg, borderCol)
					}
				})
			})
		}

		// 4. Compact Pill Composer
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(borderCol)
		ui.Row(c).FillWidth().Padding(10, 12, 11, 12).Gap(7).AlignItems(ui.Center).Shrink(0).Children(func() {
			attach := ui.ButtonBase(c.Key("drawer-attach")).Size(30, 30).Radius(15).Shrink(0).Center().
				Label(tr("发送文件或图片")).Tooltip(tr("发送文件或图片")).FocusRing(false)
			attach.Background(map[bool]ui.Color{true: t.Text.Alpha(0.14), false: t.Text.Alpha(0.07)}[attach.Hovered()])
			attach.Children(func() { sf(c, "plus", svgPlus, 13).Color(t.Text.Alpha(0.8)) })
			if attach.Clicked() && connected {
				a.pickAndSendFiles()
			}
			clipBtn := ui.ButtonBase(c.Key("drawer-send-clip")).Size(30, 30).Radius(15).Shrink(0).Center().
				Label(tr("发送剪贴板")).Tooltip(tr("主动发送本机剪贴板到电脑")).FocusRing(false)
			clipBtn.Background(map[bool]ui.Color{true: t.Text.Alpha(0.14), false: t.Text.Alpha(0.07)}[clipBtn.Hovered()])
			clipBtn.Children(func() { sf(c, "doc.on.clipboard", svgClipboard, 12.5).Color(t.Text.Alpha(0.8)) })
			if clipBtn.Clicked() && connected {
				a.sendChatClipboard(c)
			}
			in := ui.TextInput(c.Key("drawer-input"), &a.chatDraft).
				Placeholder(tr("发到电脑剪贴板，或拖入文件…")).Label(tr("发给电脑的文字")).
				Height(30).Radius(15).Padding(0, 12).Grow(1).MinWidth(0).FontSize(12.5).
				Background(t.Text.Alpha(0.04)).Border(0.5, borderCol)
			ready := connected && strings.TrimSpace(a.chatDraft) != ""
			send := ui.ButtonBase(c.Key("drawer-send")).Size(30, 30).Radius(15).Shrink(0).Center().
				Label(tr("发送")).FocusRing(false)
			bg := t.Text.Alpha(0.10)
			if ready {
				bg = macAccent(t)
			}
			send.Background(bg)
			send.Children(func() { sf(c, "arrow.up", svgUpload, 13).Color(ui.RGB(255, 255, 255)) })
			if (send.Clicked() || in.Submitted()) && ready {
				a.sendChatText(a.chatDraft)
				a.chatDraft = ""
			}
		})
	})
}

func (a *App) renderDrawerItem(c *ui.Context, it chatItem, cardBg, borderCol ui.Color) {
	t := c.Theme()
	mine := it.kind != chatClip
	ui.Row(c.Key(fmt.Sprintf("drawer-it-%d", it.id))).FillWidth().Children(func() {
		if mine {
			ui.Spacer(c)
		}
		ui.Column(c).MaxWidth(236).Shrink(1).MinWidth(0).Gap(4).AlignItems(map[bool]ui.Align{true: ui.End, false: ui.Start}[mine]).Children(func() {
			switch it.kind {
			case chatClip:
				if it.image != nil {
					ui.Column(c).Width(214).Radius(12).Clip().Background(cardBg).Border(0.5, borderCol).Children(func() {
						ui.Image(c, it.image).Fit(ui.Cover).FillWidth().Height(112).Label(tr("剪贴板图片"))
						ui.Row(c).FillWidth().Padding(6, 10).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, tr("剪贴板图片")).FontSize(11.5).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
							cp := ui.ButtonBase(c.Key(fmt.Sprintf("drawer-cp-%d", it.id))).Size(22, 22).Radius(5).Shrink(0).Center().
								Label(tr("复制")).Tooltip(tr("复制")).FocusRing(false)
							if cp.Hovered() {
								cp.Background(t.Text.Alpha(0.08))
							}
							cp.Children(func() { sf(c, "doc.on.doc", svgCopy, 11).Color(t.TextMuted) })
							if cp.Clicked() && len(it.imgPNG) > 0 {
								c.Services().WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, it.imgPNG))))
								a.noteOwnClipboardImage(it.imgPNG)
								c.Toast(tr("已复制"))
							}
						})
					})
				} else {
					ui.Row(c).Padding(7, 10).Radius(12).Gap(7).AlignItems(ui.Center).Background(cardBg).Border(0.5, borderCol).Children(func() {
						ui.Text(c, it.text).FontSize(12).Selectable().Grow(1).MinWidth(0)
						cp := ui.ButtonBase(c.Key(fmt.Sprintf("drawer-cp-%d", it.id))).Size(22, 22).Radius(5).Shrink(0).Center().
							Label(tr("复制")).Tooltip(tr("复制")).FocusRing(false)
						if cp.Hovered() {
							cp.Background(t.Text.Alpha(0.08))
						}
						cp.Children(func() { sf(c, "doc.on.doc", svgCopy, 11).Color(t.TextMuted) })
						if cp.Clicked() {
							c.WriteClipboard(it.text)
							a.chatLast = it.text
							c.Toast(tr("已复制"))
						}
					})
				}
			case chatText:
				if it.image != nil {
					ui.Image(c, it.image).Fit(ui.Cover).Width(214).Height(112).Radius(12).Label(tr("剪贴板图片"))
				} else {
					ui.Box(c).Padding(7, 11).Radius(12).Background(macAccent(t)).Children(func() {
						ui.Text(c, it.text).FontSize(12.5).TextColor(ui.RGB(255, 255, 255)).Selectable()
					})
				}
				ui.Text(c, chatStatus(it, tr("已放到电脑的剪贴板"))).FontSize(10.5).TextColor(chatStatusColor(t, it))
			case chatFile:
				ui.Column(c).Width(214).Radius(12).Clip().Background(cardBg).Border(0.5, borderCol).Children(func() {
					if it.image != nil {
						ui.Image(c, it.image).Fit(ui.Cover).FillWidth().Height(112).Label(it.name)
					}
					ui.Row(c).FillWidth().Padding(7, 10).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, it.name).FontSize(11.5).FontWeight(500).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
						ui.Text(c, humanSize(it.size)).FontSize(10.5).FontFeatures("tnum").TextColor(t.TextMuted).Shrink(0).SingleLine()
					})
				})
				where := tr("已存到电脑 · 下载/AnyRemote")
				if it.saved != "" {
					where = tr("已存到电脑：") + shortHomePath(it.saved)
				}
				ui.Text(c, chatStatus(it, where)).FontSize(10.5).TextColor(chatStatusColor(t, it)).SingleLine().TruncateMiddle()
			}
		})
	})
}
