package uiapp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// MARK: - 文件
//
// The connected computer's folders, as the phones browse them (RemoteFilesView): a file is taken
// into this computer's 下载 folder, and files picked or dropped here go into the folder shown.

type macFilesState struct {
	filesHost    string // the computer filesDir is of
	filesDir     *protocol.FileList
	filesLoading bool
	filesErr     string
	filesSeq     int // the newest listing asked for; answers to older ones are dropped
	filesHidden  bool
	filesScroll  ui.ListState
	filesJobs    []*fileJob
	downloadsDir string // tests set it; "" is ~/Downloads
}

// fileJob is a file on its way, or one that has come.
type fileJob struct {
	name   string
	up     bool
	done   atomic.Int64
	total  int64
	cancel context.CancelFunc
	saved  string
	err    string
}

func (j *fileJob) running() bool { return j.saved == "" && j.err == "" }

// joinRemote is name inside dir on the computer, which may be a Windows PC.
func joinRemote(dir, name string) string {
	sep := "/"
	if strings.Contains(dir, `\`) {
		sep = `\`
	}
	return strings.TrimSuffix(dir, sep) + sep + name
}

func (a *App) openRemoteDir(path string) {
	conn := a.conn
	if conn == nil {
		return
	}
	a.filesSeq++
	seq := a.filesSeq
	a.filesHost, a.filesLoading = a.chatHost(), true
	go func() {
		l, err := conn.ListDir(path)
		a.runUI(func() {
			if a.filesSeq != seq {
				return
			}
			a.filesLoading = false
			if err != nil {
				a.filesErr = err.Error()
				return
			}
			if a.filesDir == nil || a.filesDir.Path != l.Path {
				a.filesScroll = ui.ListState{}
			}
			a.filesDir, a.filesErr = &l, ""
		})
	}()
}

// freeName is dir/name, or "name 2.ext" and so on when that is taken.
func freeName(dir, name string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	p := filepath.Join(dir, name)
	for i := 2; ; i++ {
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s %d%s", base, i, ext))
	}
}

// localFileName is a remote file's name as a file name here: never a path out of the folder.
func localFileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`/\:`, r) || runtime.GOOS == "windows" && strings.ContainsRune(`*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	if strings.Trim(name, ". ") == "" {
		return "file"
	}
	return name
}

func (a *App) downloadRemote(dir string, f protocol.FileEntry) {
	conn := a.conn
	if conn == nil {
		return
	}
	to := a.downloadsDir
	if to == "" {
		home, _ := os.UserHomeDir()
		to = filepath.Join(home, "Downloads")
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &fileJob{name: f.Name, total: f.Size, cancel: cancel}
	a.addFileJob(j)
	go func() {
		defer cancel()
		saved, err := fetchFile(ctx, conn, joinRemote(dir, f.Name), to, localFileName(f.Name), &j.done)
		a.runUI(func() {
			switch {
			case errors.Is(err, context.Canceled):
				j.err = tr("已取消")
			case err != nil:
				j.err = err.Error()
			default:
				j.saved = saved
			}
		})
	}()
	a.tickFileJobs()
}

// fetchFile copies the computer's file remote into dir; a failed or cancelled one leaves nothing.
func fetchFile(ctx context.Context, conn *clientconn.Client, remote, dir, name string, got *atomic.Int64) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".anyremote-*.part")
	if err != nil {
		return "", err
	}
	_, err = conn.DownloadFile(ctx, remote, tmp, func(n, _ int64) { got.Store(n) })
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	dst := ""
	if err == nil {
		_ = os.Chmod(tmp.Name(), 0o644)
		dst = freeName(dir, name)
		err = os.Rename(tmp.Name(), dst)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return "", err
	}
	return dst, nil
}

// countingReader counts what is read of a file being sent.
type countingReader struct {
	r io.Reader
	n *atomic.Int64
}

func (c countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// sendToRemoteDir sends files into dir, one after another, and lists it again.
func (a *App) sendToRemoteDir(dir string, paths []string) {
	conn := a.conn
	if conn == nil {
		return
	}
	var jobs []*fileJob
	var from []string
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			j := &fileJob{name: filepath.Base(p), up: true, total: st.Size()}
			jobs, from = append(jobs, j), append(from, p)
			a.addFileJob(j)
		}
	}
	if len(jobs) == 0 {
		a.pendingToast = tr("只能发送文件，不能发送文件夹")
		return
	}
	go func() {
		for i, j := range jobs {
			saved, err := func() (string, error) {
				f, err := os.Open(from[i])
				if err != nil {
					return "", err
				}
				defer f.Close()
				res, err := conn.SendFileTo(fmt.Sprintf("f-%d-%d", i, time.Now().UnixNano()), j.name, dir, countingReader{f, &j.done}, j.total)
				if err == nil && !res.OK && res.Error != "" {
					err = errors.New(res.Error)
				}
				return firstNonEmpty(res.Path, joinRemote(dir, j.name)), err
			}()
			a.runUI(func() {
				if err != nil {
					j.err = err.Error()
				} else {
					j.saved = saved
				}
			})
		}
		a.runUI(func() {
			if a.filesDir != nil && a.filesDir.Path == dir && a.conn == conn {
				a.openRemoteDir(dir)
			}
		})
	}()
	a.tickFileJobs()
}

// addFileJob shows j on top; of the finished ones only the newest few stay.
func (a *App) addFileJob(j *fileJob) {
	keep := []*fileJob{j}
	for _, o := range a.filesJobs {
		if o.running() || len(keep) < 4 {
			keep = append(keep, o)
		}
	}
	a.filesJobs = keep
}

func (a *App) fileJobsRunning() bool {
	for _, j := range a.filesJobs {
		if j.running() {
			return true
		}
	}
	return false
}

// tickFileJobs redraws the progress a few times a second while files are on their way.
func (a *App) tickFileJobs() {
	go func() {
		for {
			time.Sleep(200 * time.Millisecond)
			more := make(chan bool, 1)
			a.runUI(func() { more <- a.fileJobsRunning() })
			select {
			case m := <-more:
				if !m {
					return
				}
			case <-time.After(5 * time.Second):
				return
			}
		}
	}()
}

func (a *App) pickAndSendToDir(dir string) {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: win, Title: tr("发送到这个文件夹"), ButtonLabel: tr("发送"), Multiple: true,
		})
		if err == nil && len(paths) > 0 {
			a.runUI(func() { a.sendToRemoteDir(dir, paths) })
		}
	}()
}

// renderFilesToolbar is the page's actions.
func (a *App) renderFilesToolbar(c *ui.Context) {
	d := a.filesDir
	if d == nil || a.filesHost != a.chatHost() {
		return
	}
	a.barSearch(c, "files-search", &a.filesQuery, tr("在这个文件夹里找"))
	a.barSort(c, "files", fileSorts(), nil)
	eye, ic, tip := "eye.slash", svgEyeSlash, tr("显示隐藏文件")
	if a.filesHidden {
		eye, ic, tip = "eye", svgEye, tr("不显示隐藏文件")
	}
	if barIcon(c, "files-hidden", eye, ic, tip, a.filesHidden).Clicked() {
		a.filesHidden = !a.filesHidden
	}
	if barIcon(c, "files-ref", "arrow.clockwise", svgRefresh, tr("刷新"), false).Clicked() {
		a.openRemoteDir(d.Path)
	}
	if barIcon(c, "files-send", "square.and.arrow.up", svgUpload, tr("发送到这个文件夹"), false).Clicked() {
		a.pickAndSendToDir(d.Path)
	}
}

// crumb is a folder on the way to the one shown.
type crumb struct{ name, path string }

// crumbsOf is the way to dir: from the home folder when it is in there, else from the top.
func crumbsOf(dir, home string) []crumb {
	sep := "/"
	if strings.Contains(dir, `\`) {
		sep = `\`
	}
	var out []crumb
	at, rest := "", dir
	if r, ok := strings.CutPrefix(dir, home); ok && home != "" && (r == "" || strings.HasPrefix(r, sep)) {
		out, at, rest = append(out, crumb{tr("主目录"), home}), home, r
	} else if strings.HasPrefix(dir, "/") {
		out = append(out, crumb{"/", "/"})
	}
	for _, name := range strings.Split(rest, sep) {
		if name == "" {
			continue
		}
		if at == "" && sep == `\` { // C:
			at = name
			out = append(out, crumb{name, name + sep})
			continue
		}
		at = strings.TrimSuffix(at, sep) + sep + name
		out = append(out, crumb{name, at})
	}
	return out
}

// renderFilePlaces is the folders most gone to, on the left.
func (a *App) renderFilePlaces(c *ui.Context, d *protocol.FileList) {
	t := c.Theme()
	ui.Column(c).Width(168).Shrink(0).FillHeight().Padding(12, 10).Gap(2).Children(func() {
		for _, p := range []struct {
			name, dir, sym string
			ic             *ui.SVG
		}{
			{tr("主目录"), "", "house", svgFolder},
			{tr("桌面"), "Desktop", "menubar.dock.rectangle", svgDisplay},
			{tr("下载"), "Downloads", "arrow.down.circle", svgDownload},
			{tr("文稿"), "Documents", "doc", svgFile},
		} {
			path := "~"
			if p.dir != "" {
				path = joinRemote(d.Home, p.dir)
			}
			on := d.Path == path || p.dir == "" && d.Path == d.Home
			b := ui.ButtonBase(c.Key("files-place-"+p.dir)).FillWidth().Height(32).Padding(0, 9).Radius(8).Gap(9).
				AlignItems(ui.Center).Label(p.name).Selected(on).FocusRing(false)
			deviceRowFill(c, b, on)
			b.Children(func() {
				ui.Box(c).Size(16, 16).Shrink(0).Center().Children(func() { sf(c, p.sym, p.ic, 13).Color(t.Text.Alpha(0.75)) })
				ui.Text(c, p.name).FontSize(13).Grow(1).MinWidth(0).SingleLine()
			})
			if b.Clicked() {
				a.openRemoteDir(path)
			}
		}
	})
	ui.Box(c).Width(0.5).FillHeight().Shrink(0).Background(t.Text.Alpha(0.1))
}

func (a *App) renderMacFiles(c *ui.Context) {
	if a.filesHost != a.chatHost() { // another computer than the one listed last
		a.filesDir, a.filesErr = nil, ""
		a.openRemoteDir("~")
	}
	if d := a.filesDir; d != nil && d.Home != "" {
		ui.Row(c).Grow(1).Basis(0).FillWidth().Children(func() {
			a.renderFilePlaces(c, d)
			a.renderFilesArea(c)
		})
		return
	}
	a.renderFilesArea(c)
}

func (a *App) renderFilesArea(c *ui.Context) {
	t := c.Theme()
	area := ui.Column(c.Key("files-area")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).AlignSelf(ui.Stretch)
	if files := area.DroppedFiles(); len(files) > 0 && a.filesDir != nil {
		a.sendToRemoteDir(a.filesDir.Path, files)
	}
	area.Children(func() {
		d := a.filesDir
		if d == nil {
			ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Gap(10).Children(func() {
				if a.filesErr == "" {
					ui.Spinner(c)
					return
				}
				ui.Text(c, a.filesErr).FontSize(12.5).TextColor(t.Danger).Selectable()
				if macButton(c.Key("files-again"), tr("重试"), false).Clicked() {
					a.filesErr = ""
					a.openRemoteDir("~")
				}
			})
			return
		}
		ui.Row(c).FillWidth().Height(44).Padding(0, 16, 0, 12).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
			if barIcon(c, "files-up", "chevron.up", svgChevronUp, tr("上一级"), false).Disabled(d.Parent == "").Clicked() && d.Parent != "" {
				a.openRemoteDir(d.Parent)
			}
			way := crumbsOf(d.Path, d.Home)
			if len(way) > 5 { // the ends say where it is
				way = append(way[:1:1], append([]crumb{{"…", way[len(way)-4].path}}, way[len(way)-3:]...)...)
			}
			for i, cr := range way {
				last := i == len(way)-1
				if i > 0 {
					sf(c, "chevron.right", svgChevronRight, 9).Color(t.TextMuted)
				}
				b := ui.ButtonBase(c.Key("files-way-"+cr.path)).Height(26).Padding(0, 7).Radius(7).Center().Shrink(1).MinWidth(0).Label(cr.name).FocusRing(false)
				if b.Hovered() && !last {
					b.Background(t.Text.Alpha(0.07))
				}
				weight, col := 400, t.TextMuted
				if last {
					weight, col = 600, t.Text
				}
				b.Children(func() { ui.Text(c, cr.name).FontSize(13).FontWeight(weight).TextColor(col).SingleLine() })
				if b.Clicked() && !last {
					a.openRemoteDir(cr.path)
				}
			}
			ui.Spacer(c)
			if a.filesLoading {
				ui.Spinner(c).Size(14, 14)
			}
		})
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(t.Text.Alpha(0.08))
		if a.filesErr != "" {
			ui.Text(c, a.filesErr).FontSize(12).TextColor(t.Danger).Padding(8, 14)
		}
		q := queryOf(a.filesQuery)
		var list []protocol.FileEntry
		for _, f := range d.Entries {
			if (a.filesHidden || !f.Hidden) && nameMatches(f.Name, q) {
				list = append(list, f)
			}
		}
		switch a.pageSort("files", fileSorts()) { // the computer lists them by name, folders first
		case "time":
			slices.SortStableFunc(list, func(x, y protocol.FileEntry) int { return cmp.Compare(y.ModTime, x.ModTime) })
		case "size":
			slices.SortStableFunc(list, func(x, y protocol.FileEntry) int { return cmp.Compare(y.Size, x.Size) })
		}
		if len(list) == 0 {
			ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Children(func() {
				msg := tr("这个文件夹是空的")
				if q != "" {
					msg = tr("没有符合的文件")
				}
				ui.Text(c, msg).FontSize(12.5).TextColor(t.TextMuted)
			})
		} else {
			ui.List(c.Key("files-list"), &a.filesScroll, len(list), func(i int) {
				a.renderRemoteFile(c, d.Path, list[i])
			}).Grow(1).Basis(0).FillWidth()
		}
		a.renderFileJobs(c)
	})
}

func (a *App) renderRemoteFile(c *ui.Context, dir string, f protocol.FileEntry) {
	t := c.Theme()
	row := ui.ButtonBase(c.Key("file-"+f.Name)).FillWidth().Height(38).Padding(0, 14).Gap(10).AlignItems(ui.Center).
		Label(f.Name).FocusRing(false)
	if row.Hovered() {
		row.Background(t.Text.Alpha(0.05))
	}
	get := false
	row.Children(func() {
		name, col := t.Text, t.TextMuted
		if f.Hidden {
			name = t.TextMuted
		}
		if f.Dir {
			sf(c, "folder.fill", svgFolder, 16).Color(macAccent(t))
		} else {
			sf(c, "doc", svgFile, 16).Color(col)
		}
		ui.Text(c, f.Name).FontSize(13).TextColor(name).Grow(1).MinWidth(0).SingleLine().TruncateMiddle()
		if !f.Dir {
			ui.Text(c, humanSize(f.Size)).FontSize(11.5).TextColor(col).FontFeatures("tnum").SingleLine().Shrink(0)
		}
		ui.Text(c, shortWhen(time.Unix(f.ModTime, 0))).FontSize(11.5).TextColor(col).FontFeatures("tnum").Width(104).Shrink(0).SingleLine().TextAlign(ui.End)
		ui.Box(c).Size(26, 26).Shrink(0).Center().Children(func() {
			if f.Dir {
				sf(c, "chevron.right", svgChevronRight, 11).Color(col)
				return
			}
			get = toolbarIconButton(c.Key("file-get-"+f.Name), "arrow.down.circle", svgDownload, tr("下载到这台电脑"), false).Clicked()
		})
	})
	row.ContextMenu(func(m *ui.Menu) {
		if f.Dir {
			if m.Item(tr("打开")).Chosen() {
				a.openRemoteDir(joinRemote(dir, f.Name))
			}
		} else if m.Item(tr("下载到这台电脑")).Chosen() {
			get = true
		}
		if m.Item(tr("拷贝路径")).Chosen() {
			c.WriteClipboard(joinRemote(dir, f.Name))
		}
	})
	switch {
	case get:
		a.downloadRemote(dir, f)
	case f.Dir && row.Clicked():
		a.openRemoteDir(joinRemote(dir, f.Name))
	}
}

// renderFileJobs is the files on their way, and the last that came, at the page's foot.
func (a *App) renderFileJobs(c *ui.Context) {
	if len(a.filesJobs) == 0 {
		return
	}
	t := c.Theme()
	ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(t.Text.Alpha(0.08))
	ui.Column(c).FillWidth().Padding(6, 14).Shrink(0).Children(func() {
		for i, j := range a.filesJobs {
			ui.Row(c.Key(fmt.Sprintf("job-%d", i))).FillWidth().Height(30).Gap(10).AlignItems(ui.Center).Children(func() {
				if j.up {
					sf(c, "arrow.up", svgUpload, 12).Color(t.TextMuted)
				} else {
					sf(c, "arrow.down", svgDownload, 12).Color(t.TextMuted)
				}
				ui.Text(c, j.name).FontSize(12.5).Shrink(1).MinWidth(0).SingleLine().TruncateMiddle()
				ui.Spacer(c)
				switch {
				case j.err != "":
					ui.Text(c, j.err).FontSize(11.5).TextColor(t.Danger).SingleLine()
				case j.saved != "" && j.up:
					ui.Text(c, tr("已存到这个文件夹")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				case j.saved != "":
					ui.Text(c, tr("已存到「下载」")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
					if macLink(c, fmt.Sprintf("job-show-%d", i), tr("在文件夹中显示")) {
						mygo.Shell.ShowItemInFolder(j.saved)
					}
				default:
					pct := 0
					if j.total > 0 {
						pct = int(min(j.done.Load()*100/j.total, 100))
					}
					ui.Text(c, fmt.Sprintf("%d%% · %s", pct, humanSize(j.total))).FontSize(11.5).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
					if j.cancel != nil && macLink(c, fmt.Sprintf("job-stop-%d", i), tr("取消")) {
						j.cancel()
					}
				}
			})
		}
	})
}
