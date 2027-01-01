package uiapp

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"
)

// macOr picks the Mac's value or the phone's.
func macOr(mac, phone float32) float32 {
	if macStyle {
		return mac
	}
	return phone
}

// macLink is a small accent-colored text link, the Mac way to offer a side path.
func macLink(c *ui.Context, key, text string) bool {
	b := ui.ButtonBase(c.Key(key)).Padding(2, 4).Label(text).AlignSelf(ui.Start).FocusRing(false)
	t := c.Theme()
	col := t.Text.Alpha(0.62)
	if b.Hovered() {
		col = t.Text
	}
	b.Children(func() { ui.Text(c, text).FontSize(12.5).FontWeight(500).TextColor(col) })
	return b.Clicked()
}

// sendFilesToWindow sends dropped files to the computer, which saves them in its
// ~/Downloads/SnowRemote and pastes them into windowID.
func (a *App) sendFilesToWindow(c *ui.Context, files []string, windowID uint32) {
	conn := a.conn
	if conn == nil {
		return
	}
	c.Toast(fmt.Sprintf(tr("正在发送 %d 个文件到电脑…"), len(files)))
	go func() {
		sent, pasted := 0, false
		var lastErr error
		for _, p := range files {
			f, err := os.Open(p)
			if err != nil {
				lastErr = err
				continue
			}
			st, err := f.Stat()
			if err != nil || st.IsDir() {
				f.Close()
				continue
			}
			res, err := conn.SendFile(fmt.Sprintf("d-%d", time.Now().UnixNano()), filepath.Base(p), f, st.Size(), windowID, true)
			f.Close()
			if err != nil {
				lastErr = err
				continue
			}
			sent++
			pasted = pasted || res.Pasted
		}
		a.runUI(func() {
			switch {
			case lastErr != nil && sent == 0:
				a.pendingToast = tr("文件发送失败：") + lastErr.Error()
			case pasted:
				a.pendingToast = fmt.Sprintf(tr("已发送至电脑并粘贴（%d 个）"), sent)
			default:
				a.pendingToast = fmt.Sprintf(tr("已保存至电脑的 下载/SnowRemote（%d 个）"), sent)
			}
		})
	}()
}
