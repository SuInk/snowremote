package uiapp

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
)

const feedbackLimit = "最多 5 个附件，共 10 MB，请先隐去敏感信息"
const feedbackReadError = "无法读取附件，请选择非空的普通文件"

func readFeedbackFiles(files []account.FeedbackFile, paths []string) ([]account.FeedbackFile, string) {
	if len(files)+len(paths) > 5 {
		return nil, feedbackLimit
	}
	remaining := 10 << 20
	for _, file := range files {
		remaining -= len(file.Data)
	}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil, feedbackReadError
		}
		if info.Size() > int64(remaining) {
			return nil, feedbackLimit
		}
		f, err := os.Open(path)
		if err != nil {
			return nil, feedbackReadError
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(remaining)+1))
		f.Close()
		if err != nil || len(data) == 0 {
			return nil, feedbackReadError
		}
		remaining -= len(data)
		if remaining < 0 {
			return nil, feedbackLimit
		}
		files = append(files, account.FeedbackFile{Name: filepath.Base(path), Data: data})
	}
	return files, ""
}

func (a *App) pickFeedbackFiles() {
	a.fbPicking = true
	win, title, files := a.win, tr("添加图片或文件"), a.fbFiles
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: title, Multiple: true})
		var problem string
		if err != nil {
			problem = feedbackReadError
		} else {
			files, problem = readFeedbackFiles(files[:len(files):len(files)], paths)
		}
		a.runUI(func() {
			a.fbPicking = false
			if problem != "" {
				a.fbErr = tr(problem)
				return
			}
			if len(paths) > 0 {
				a.fbFiles = files
				a.fbSent = false
				a.fbErr = ""
			}
		})
	}()
}

func (a *App) renderFeedbackFiles(c *ui.Context) {
	busy := a.fbBusy || a.fbPicking
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		if len(a.fbFiles) < 5 && macButton(c.Key("fb-add"), tr("添加图片或文件"), false).Disabled(busy).Clicked() && !busy {
			a.pickFeedbackFiles()
		}
		ui.Text(c, tr(feedbackLimit)).FontSize(12).TextColor(c.Theme().TextMuted)
		remove := -1
		for i, file := range a.fbFiles {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, file.Name).Grow(1).MinWidth(0).FontSize(12)
				ui.Text(c, fmt.Sprintf("%d KB", (len(file.Data)+1023)/1024)).FontSize(12)
				if !busy && macLink(c, fmt.Sprintf("fb-remove-%d", i), tr("移除")) {
					remove = i
				}
			})
		}
		if remove >= 0 {
			a.fbFiles = slices.Delete(a.fbFiles, remove, remove+1)
			a.fbErr = ""
		}
	})
}
