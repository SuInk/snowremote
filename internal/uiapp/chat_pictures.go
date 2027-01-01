package uiapp

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// MARK: - Pictures pasted into a conversation, and copied out of it
//
// A picture pasted into the box waits over it, to be looked at or taken off, and goes out with 发送:
// what is on the clipboard isn't always what one thinks.

// pastedPicture is a picture pasted into the box and not sent yet.
type pastedPicture struct {
	id   int
	data []byte // PNG
	bmp  *ui.Bitmap
}

const pastedMost = 9 // waiting at once

// takePaste is a paste into the box of a conversation: files go out as when dropped there, a picture
// waits over the box. Text, and what has text with its picture (a spreadsheet's cells), pastes as usual.
func (a *App) takePaste(svc ui.Services, to chatTo, text string) bool {
	if to.id == "" {
		return false
	}
	data := svc.ReadClipboardData(transfer.FileList, transfer.PNG)
	if files, err := data.Files(); err == nil && len(files) > 0 {
		a.sendChatFiles(to, files)
		return true
	}
	if text != "" {
		return false
	}
	b, err := data.Read(transfer.PNG)
	if err != nil || len(b) == 0 || len(a.chatPasted[to.id]) >= pastedMost {
		return false
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return false
	}
	if a.chatPasted == nil {
		a.chatPasted = map[string][]pastedPicture{}
	}
	a.pastedSeq++
	a.chatPasted[to.id] = append(a.chatPasted[to.id], pastedPicture{a.pastedSeq, b, thumbBitmap(chatThumb(img))})
	return true
}

// sendPasted sends the pictures waiting over the box.
func (a *App) sendPasted(to chatTo) {
	waiting := a.chatPasted[to.id]
	delete(a.chatPasted, to.id)
	for _, p := range waiting {
		if err := a.sendPictureData(to, p.data); err != nil {
			a.pendingToast = tr("图片发送失败：") + err.Error()
		}
	}
}

// outboxDir is where pictures that are in no file of the user's wait to be sent; they are deleted once
// they are.
func (a *App) outboxDir() string { return filepath.Join(dirOrDefault(a.configDir), "outbox") }

// sendPictureData sends a picture that is in no file.
func (a *App) sendPictureData(to chatTo, data []byte) error {
	dir := a.outboxDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	name := fmt.Sprintf(tr("剪贴板图片 %s.png"), time.Now().Format("150405"))
	p := filepath.Join(dir, name)
	for i := 2; fileThere(p); i++ { // pasted within the same second
		p = filepath.Join(dir, fmt.Sprintf("%d-%s", i, name))
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return err
	}
	a.sendChatFiles(to, []string{p})
	if i := slices.IndexFunc(a.chatItems, func(it chatItem) bool { return it.id == a.chatSeq }); i >= 0 {
		a.chatItems[i].full = data
	}
	return nil
}

// renderPasted is the pictures waiting over the box, each with a cross.
func (a *App) renderPasted(c *ui.Context, to chatTo) {
	waiting := a.chatPasted[to.id]
	if len(waiting) == 0 {
		return
	}
	t := c.Theme()
	drop := 0
	ui.Row(c.Key("chat-pasted")).FillWidth().Padding(10, 16, 0, 16).Gap(8).Wrap().Shrink(0).Children(func() {
		for _, p := range waiting {
			ui.Box(c.Key(fmt.Sprintf("chat-pasted-%d", p.id))).Size(64, 64).Radius(10).Clip().Border(0.5, t.Text.Alpha(0.2)).Children(func() {
				ui.Image(c, p.bmp).Fill().Fit(ui.Cover).Label(tr("要发的图片"))
				x := ui.ButtonBase(c.Key(fmt.Sprintf("chat-pasted-x-%d", p.id))).Absolute().Right(3).Top(3).Size(20, 20).Radius(10).
					Center().Background(ui.RGBA(0, 0, 0, 0.6)).Label(tr("去掉这张图片")).FocusRing(false)
				x.Children(func() { sf(c, "xmark", svgClose, 9).Color(ui.RGB(255, 255, 255)) })
				if x.Clicked() {
					drop = p.id
				}
			})
		}
	})
	if drop != 0 {
		a.chatPasted[to.id] = slices.DeleteFunc(waiting, func(p pastedPicture) bool { return p.id == drop })
	}
}

// pictureData is a message's picture as large as it is still to be had; small says only the copy kept
// with the message is.
func (it chatItem) pictureData() (data []byte, small bool) {
	if len(it.full) > 0 {
		return it.full, false
	}
	files := []string{it.from, it.path}
	if it.kind == chatGot { // of one sent, saved is a path on the other computer
		files = []string{it.saved}
	}
	for _, p := range files {
		if p == "" {
			continue
		}
		if b, err := os.ReadFile(p); err == nil {
			return b, false
		}
	}
	return it.thumb, true
}

// asPNG is a picture as every app takes it from a clipboard.
func asPNG(data []byte) ([]byte, error) {
	if http.DetectContentType(data) == "image/png" {
		return data, nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	err = png.Encode(&out, img)
	return out.Bytes(), err
}

// copyPicture puts a message's picture on this computer's clipboard.
func (a *App) copyPicture(svc ui.Services, it chatItem) {
	go func() { // a photo takes a moment
		data, small := it.pictureData()
		b, err := asPNG(data)
		if err != nil && !small {
			small = true
			b, err = asPNG(it.thumb)
		}
		a.runUI(func() {
			switch {
			case err != nil:
				a.pendingToast = tr("无法复制该图片")
				return
			case small:
				a.pendingToast = tr("原图已不存在，已复制预览缩略图")
			default:
				a.pendingToast = tr("已拷贝")
			}
			svc.WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, b))))
		})
	}()
}
