package host

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// Files the phone sends the computer: saved in ~/Downloads/AnyRemote, then, when asked, put on
// the clipboard and pasted into the window being watched.

const maxUploadSize = 2 << 30 // 2 GiB

type upload struct {
	f     *os.File
	path  string
	size  int64
	wrote int64
}

type uploads struct {
	mu sync.Mutex
	m  map[string]*upload
}

// ReceivedFile is a file a device sent this computer.
type ReceivedFile struct {
	DeviceID, DeviceName string
	Path                 string
	Size                 int64
}

// OnFileReceived is told of each file a device sent, once it is saved; not of one pasted into the
// window being watched, nor of what this computer's own app sends itself.
func (s *Server) OnFileReceived(fn func(ReceivedFile)) {
	s.receivedMu.Lock()
	s.onReceived = fn
	s.receivedMu.Unlock()
}

func (s *Server) fileReceived(f ReceivedFile) {
	s.receivedMu.Lock()
	fn := s.onReceived
	s.receivedMu.Unlock()
	if fn != nil && f.DeviceID != s.HostID() {
		fn(f)
	}
}

// UploadDir is where files received by this computer go.
func UploadDir() (string, error) { return uploadDir() }

// FreePath is where a received file named name goes in dir, beside any of that name there.
func FreePath(dir, name string) string { return freePath(dir, safeName(name)) }

// uploadDir is where received files go.
func uploadDir() (string, error) {
	if d := os.Getenv("ANYREMOTE_UPLOAD_DIR"); d != "" { // tests
		return d, os.MkdirAll(d, 0o755)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, "Downloads", "AnyRemote")
	return dir, os.MkdirAll(dir, 0o755)
}

// safeName keeps a sent file's name to a plain name in the folder (no paths, no hidden files).
func safeName(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if name == "" || name == "/" {
		name = "file-" + time.Now().Format("20060102-150405")
	}
	return name
}

// freePath is dir/name, or dir/name (2) and so on when that exists.
func freePath(dir, name string) string {
	p := filepath.Join(dir, name)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
}

func (c *clientConn) handleFileChunk(ch protocol.FileChunk) {
	fail := func(why string) {
		c.uploads.mu.Lock()
		if u := c.uploads.m[ch.UploadID]; u != nil {
			_ = u.f.Close()
			_ = os.Remove(u.path)
			delete(c.uploads.m, ch.UploadID)
		}
		c.uploads.mu.Unlock()
		out, _ := protocol.NewEnvelope(protocol.MsgFileResult, "", protocol.FileResult{UploadID: ch.UploadID, Error: why})
		_ = c.sendEnvelope(out)
	}
	if ch.UploadID == "" || ch.Size < 0 || ch.Size > maxUploadSize {
		fail("文件太大或无效")
		return
	}

	c.uploads.mu.Lock()
	if c.uploads.m == nil {
		c.uploads.m = map[string]*upload{}
	}
	u := c.uploads.m[ch.UploadID]
	if u == nil {
		if ch.Offset != 0 {
			c.uploads.mu.Unlock()
			fail("文件的开头丢了，请重发")
			return
		}
		dir, err := uploadDir()
		if ch.Dir != "" {
			dir, err = expandHome(ch.Dir), nil
			if st, serr := os.Stat(dir); serr != nil || !st.IsDir() {
				err = errors.New("没有这个文件夹")
			}
		}
		if err != nil {
			c.uploads.mu.Unlock()
			fail("电脑上建不了下载文件夹：" + err.Error())
			return
		}
		path := freePath(dir, safeName(ch.Name))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			c.uploads.mu.Unlock()
			fail("电脑上存不了这个文件：" + err.Error())
			return
		}
		u = &upload{f: f, path: path, size: ch.Size}
		c.uploads.m[ch.UploadID] = u
	}
	c.uploads.mu.Unlock()

	if ch.Offset != u.wrote || u.wrote+int64(len(ch.Data)) > u.size {
		fail("文件传到一半乱了，请重发")
		return
	}
	if _, err := u.f.Write(ch.Data); err != nil {
		fail("写文件失败：" + err.Error())
		return
	}
	u.wrote += int64(len(ch.Data))
	if !ch.Final {
		return
	}
	c.uploads.mu.Lock()
	delete(c.uploads.m, ch.UploadID)
	c.uploads.mu.Unlock()
	if err := u.f.Close(); err != nil || u.wrote != u.size {
		_ = os.Remove(u.path)
		out, _ := protocol.NewEnvelope(protocol.MsgFileResult, "", protocol.FileResult{UploadID: ch.UploadID, Error: "文件不完整，请重发"})
		_ = c.sendEnvelope(out)
		return
	}

	res := protocol.FileResult{UploadID: ch.UploadID, OK: true, Path: u.path}
	if ch.Paste && ch.WindowID != 0 {
		if fc, ok := c.srv.plat.(platform.FileClipboard); ok && fc.WriteClipboardFiles([]string{u.path}) == nil {
			// Into the window being watched, as if dropped from Finder's copy.
			_ = c.srv.plat.InjectInput(protocol.InputEvent{WindowID: ch.WindowID, Kind: protocol.InputKeyShortcut, Key: "v", Modifiers: []string{"cmd"}})
			res.Pasted = true
		}
	}
	if !res.Pasted { // a pasted one shows where it went
		c.srv.fileReceived(ReceivedFile{DeviceID: c.deviceID, DeviceName: c.deviceName, Path: u.path, Size: u.size})
	}
	out, _ := protocol.NewEnvelope(protocol.MsgFileResult, "", res)
	_ = c.sendEnvelope(out)
}

// closeUploads drops files a phone left half sent when it disconnected.
func (c *clientConn) closeUploads() {
	c.uploads.mu.Lock()
	defer c.uploads.mu.Unlock()
	for id, u := range c.uploads.m {
		_ = u.f.Close()
		_ = os.Remove(u.path)
		delete(c.uploads.m, id)
	}
}
