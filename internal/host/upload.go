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

// Files the phone sends the computer: saved in ~/Downloads/SnowRemote, then, when asked, put on
// the clipboard and pasted into the window being watched.

const maxUploadSize = 2 << 30 // 2 GiB

type upload struct {
	f     *os.File
	path  string
	size  int64
	wrote int64
	told  time.Time // when OnFileReceived last heard of it
}

type uploads struct {
	mu sync.Mutex
	m  map[string]*upload
}

// uploadTellEvery is how often OnFileReceived hears of a file still on its way.
const uploadTellEvery = 250 * time.Millisecond

// ReceivedFile is a file a device sends this computer: on its way until Done or Failed.
type ReceivedFile struct {
	DeviceID, DeviceName string
	UploadID             string // the same from start to end; the device's own
	Path                 string
	Size, Got            int64
	Done                 bool // it is all there, at Path
	Pasted               bool // and went into the window being watched
	Failed               bool // it broke off, and nothing is left of it
}

// OnFileReceived is told of each file a device sends: now and then on its way, when it takes more
// than a moment, and once it is saved or broke off. Not of what this computer's own app sends itself.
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
	dir := filepath.Join(home, "Downloads", "SnowRemote")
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

// received is what OnFileReceived is told of an upload.
func (c *clientConn) received(id string, u *upload) ReceivedFile {
	return ReceivedFile{DeviceID: c.deviceID, DeviceName: c.deviceName, UploadID: id, Path: u.path, Size: u.size, Got: u.wrote}
}

// uploadBroke tells that an upload is gone, if it was told of at all.
func (c *clientConn) uploadBroke(id string, u *upload) {
	if !u.told.IsZero() {
		f := c.received(id, u)
		f.Failed = true
		c.srv.fileReceived(f)
	}
}

func (c *clientConn) handleFileChunk(ch protocol.FileChunk) {
	fail := func(why string) {
		c.uploads.mu.Lock()
		u := c.uploads.m[ch.UploadID]
		if u != nil {
			_ = u.f.Close()
			_ = os.Remove(u.path)
			delete(c.uploads.m, ch.UploadID)
		}
		c.uploads.mu.Unlock()
		if u != nil {
			c.uploadBroke(ch.UploadID, u)
		}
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
			fail("文件起始分片缺失，请重新发送")
			return
		}
		dir, err := uploadDir()
		if ch.Dir != "" {
			dir, err = expandHome(ch.Dir), nil
			if st, serr := os.Stat(dir); serr != nil || !st.IsDir() {
				err = errors.New("目标文件夹不存在")
			}
		}
		if err != nil {
			c.uploads.mu.Unlock()
			fail("无法在电脑上创建下载目录：" + err.Error())
			return
		}
		path := freePath(dir, safeName(ch.Name))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			c.uploads.mu.Unlock()
			fail("无法在电脑上创建文件：" + err.Error())
			return
		}
		u = &upload{f: f, path: path, size: ch.Size}
		c.uploads.m[ch.UploadID] = u
	}
	c.uploads.mu.Unlock()

	if ch.Offset != u.wrote || u.wrote+int64(len(ch.Data)) > u.size {
		fail("文件传输偏移异常，请重新发送")
		return
	}
	if _, err := u.f.Write(ch.Data); err != nil {
		fail("写入文件失败：" + err.Error())
		return
	}
	u.wrote += int64(len(ch.Data))
	if !ch.Final {
		if now := time.Now(); now.Sub(u.told) >= uploadTellEvery {
			u.told = now
			c.srv.fileReceived(c.received(ch.UploadID, u))
		}
		return
	}
	c.uploads.mu.Lock()
	delete(c.uploads.m, ch.UploadID)
	c.uploads.mu.Unlock()
	if err := u.f.Close(); err != nil || u.wrote != u.size {
		_ = os.Remove(u.path)
		c.uploadBroke(ch.UploadID, u)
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
	done := c.received(ch.UploadID, u)
	done.Done, done.Pasted = true, res.Pasted
	c.srv.fileReceived(done)
	out, _ := protocol.NewEnvelope(protocol.MsgFileResult, "", res)
	_ = c.sendEnvelope(out)
}

// closeUploads drops files a phone left half sent when it disconnected.
func (c *clientConn) closeUploads() {
	c.uploads.mu.Lock()
	left := c.uploads.m
	c.uploads.m = nil
	c.uploads.mu.Unlock()
	for id, u := range left {
		_ = u.f.Close()
		_ = os.Remove(u.path)
		c.uploadBroke(id, u)
	}
}
