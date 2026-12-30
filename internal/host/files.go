package host

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"anyremote/internal/protocol"
)

// 文件传输: a device on this computer's account browses its folders and takes files from them,
// a piece at a time on request, so a download never crowds out the picture or input.

const maxFileRead = 512 * 1024

// expandHome turns "", "~" and "~/x" into paths under the home folder.
func expandHome(p string) string {
	home, _ := os.UserHomeDir()
	switch {
	case p == "" || p == "~":
		return home
	case strings.HasPrefix(p, "~/"):
		return filepath.Join(home, p[2:])
	}
	return filepath.Clean(p)
}

func (c *clientConn) listFiles(req protocol.FileListRequest, reqID string) {
	dir := expandHome(req.Path)
	home, _ := os.UserHomeDir()
	res := protocol.FileList{Path: dir, Home: home, Entries: []protocol.FileEntry{}}
	if parent := filepath.Dir(dir); parent != dir {
		res.Parent = parent
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		res.Error = fileError(err)
	}
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			continue
		}
		isDir := info.IsDir()
		if info.Mode()&os.ModeSymlink != 0 { // a link to a folder is opened like a folder
			if st, err := os.Stat(filepath.Join(dir, e.Name())); err == nil {
				isDir, info = st.IsDir(), st
			}
		}
		res.Entries = append(res.Entries, protocol.FileEntry{
			Name: e.Name(), Dir: isDir, Size: info.Size(), ModTime: info.ModTime().Unix(),
			Hidden: strings.HasPrefix(e.Name(), "."),
		})
	}
	sort.SliceStable(res.Entries, func(i, j int) bool {
		a, b := res.Entries[i], res.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	env, _ := protocol.NewEnvelope(protocol.MsgFileListResult, reqID, res)
	_ = c.sendEnvelope(env)
}

func (c *clientConn) readFile(req protocol.FileReadRequest, reqID string) {
	path := expandHome(req.Path)
	res := protocol.FileReadResult{Path: path, Offset: req.Offset}
	send := func() {
		env, _ := protocol.NewEnvelope(protocol.MsgFileReadResult, reqID, res)
		_ = c.sendEnvelope(env)
	}
	n := req.Length
	if n <= 0 || n > maxFileRead {
		n = maxFileRead
	}
	f, err := os.Open(path)
	if err != nil {
		res.Error = fileError(err)
		send()
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() || req.Offset < 0 {
		res.Error = "这不是一个文件"
		send()
		return
	}
	res.Size = st.Size()
	c.offers.beingRead(path)
	buf := make([]byte, n)
	got, err := f.ReadAt(buf, req.Offset)
	if err != nil && !errors.Is(err, io.EOF) {
		res.Error = fileError(err)
		send()
		return
	}
	res.Data = buf[:got]
	res.EOF = req.Offset+int64(got) >= st.Size()
	send()
}

func fileError(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "找不到这个文件或文件夹"
	case errors.Is(err, os.ErrPermission):
		return "没有权限打开（可在电脑的「系统设置 › 隐私与安全性 › 完全磁盘访问权限」里允许 SnowRemote）"
	}
	return err.Error()
}
