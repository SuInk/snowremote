package mobilecore

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"anyremote/internal/clientconn"
)

// 文件传输: browse the computer's folders, take files from it, and send files into a folder.

var downloads struct {
	mu     sync.Mutex
	cancel map[string]context.CancelFunc
}

// ListDir lists a folder of the connected computer ("" for the home folder) as a
// protocol.FileList in JSON.
func (c *Core) ListDir(path string) (string, error) {
	cli := c.client()
	if cli == nil {
		return "", errors.New("还没有连接电脑")
	}
	res, err := cli.ListDir(path)
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(res)
	return string(b), nil
}

// DownloadFile copies remotePath of the computer into localDir and returns the saved file's
// path. Progress comes as EventFileProgress with downloadID as its upload_id. A failed or
// cancelled download leaves no file.
func (c *Core) DownloadFile(downloadID, remotePath, localDir string) (string, error) {
	cli := c.client()
	if cli == nil {
		return "", errors.New("还没有连接电脑")
	}
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		return "", err
	}
	dst := filepath.Join(localDir, filepath.Base(remotePath))
	if err := c.download(cli, downloadID, remotePath, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// TakeOffer takes the file the computer sent (EventFileOffer) into localDir as name, tells the
// computer how it went, and returns the saved file's path. Progress as for DownloadFile, under
// offerID. localDir should be one of its own: a file of that name there is replaced.
func (c *Core) TakeOffer(offerID, remotePath, name, localDir string) (string, error) {
	cli := c.client()
	if cli == nil {
		return "", errors.New("还没有连接电脑")
	}
	name = filepath.Base(filepath.Clean("/" + strings.ReplaceAll(name, "\\", "/")))
	if name == "/" || name == "." {
		name = "file"
	}
	dst := filepath.Join(localDir, name)
	err := cli.VerifyFileSender(context.Background())
	if err == nil {
		err = os.MkdirAll(localDir, 0o755)
	}
	if err == nil {
		err = c.download(cli, offerID, remotePath, dst)
	}
	if aerr := cli.AnswerOffer(offerID, err); err == nil && aerr != nil {
		log.Printf("[mobilecore] the computer wasn't told its file arrived: %v", aerr)
	}
	if err != nil {
		return "", err
	}
	return dst, nil
}

// download copies remotePath of the computer to dst.
func (c *Core) download(cli *clientconn.Client, downloadID, remotePath, dst string) error {
	f, err := os.Create(dst + ".part")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	downloads.mu.Lock()
	if downloads.cancel == nil {
		downloads.cancel = map[string]context.CancelFunc{}
	}
	downloads.cancel[downloadID] = cancel
	downloads.mu.Unlock()
	defer func() {
		downloads.mu.Lock()
		delete(downloads.cancel, downloadID)
		downloads.mu.Unlock()
		cancel()
	}()

	_, err = cli.DownloadFile(ctx, remotePath, f, func(got, total int64) {
		c.emit(EventFileProgress, map[string]any{"upload_id": downloadID, "sent": got, "total": total})
	})
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dst + ".part")
		if errors.Is(err, context.Canceled) {
			return errors.New("已取消")
		}
		return err
	}
	_ = os.Remove(dst)
	if err := os.Rename(dst+".part", dst); err != nil {
		return err
	}
	return nil
}

// CancelDownload stops a DownloadFile in progress.
func (c *Core) CancelDownload(downloadID string) {
	downloads.mu.Lock()
	cancel := downloads.cancel[downloadID]
	downloads.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// SendFileTo sends a file of this device into folder dir of the computer; it answers as
// SendFile, with progress as EventFileProgress for uploadID.
func (c *Core) SendFileTo(uploadID, path, name, dir string) (string, error) {
	cli := c.client()
	if cli == nil {
		return "", errors.New("还没有连接电脑")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if name == "" {
		name = filepath.Base(path)
	}
	res, err := cli.SendFileTo(uploadID, name, dir, f, st.Size())
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(res)
	return string(b), nil
}
