package clientconn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"anyremote/internal/protocol"
)

// 文件传输: the computer's folders, and files taken from them a piece at a time.

const (
	fileReadPiece = 256 * 1024
	fileReadAhead = 4 // pieces asked for at once: enough to fill a slow link without hogging it
)

// deliverAnswer hands an answer to the request waiting for it; false when none is.
func (c *Client) deliverAnswer(env protocol.Envelope) bool {
	if env.RequestID == "" {
		return false
	}
	c.fileMu.Lock()
	ch := c.reqWait[env.RequestID]
	delete(c.reqWait, env.RequestID)
	c.fileMu.Unlock()
	if ch == nil {
		return false
	}
	ch <- env
	return true
}

// ask sends a request and returns a channel for its answer, and a func to stop waiting.
func (c *Client) ask(t protocol.MessageType, payload any) (<-chan protocol.Envelope, func(), error) {
	id := fmt.Sprintf("q%d", c.reqSeq.Add(1))
	ch := make(chan protocol.Envelope, 1)
	c.fileMu.Lock()
	if c.reqWait == nil {
		c.reqWait = map[string]chan protocol.Envelope{}
	}
	c.reqWait[id] = ch
	c.fileMu.Unlock()
	forget := func() {
		c.fileMu.Lock()
		delete(c.reqWait, id)
		c.fileMu.Unlock()
	}
	env, err := protocol.NewEnvelope(t, id, payload)
	if err == nil {
		c.writeMu.Lock()
		err = writeJSONEnvelope(c.ws, c.sec, env)
		c.writeMu.Unlock()
	}
	if err != nil {
		forget()
		return nil, nil, err
	}
	return ch, forget, nil
}

func (c *Client) await(ctx context.Context, ch <-chan protocol.Envelope, out any) error {
	select {
	case env := <-ch:
		return json.Unmarshal(env.Payload, out)
	case <-c.closed:
		return errors.New("连接断开了")
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(30 * time.Second):
		return errors.New("电脑没有回应")
	}
}

// ListDir lists a folder of the computer ("" or "~": the home folder).
func (c *Client) ListDir(path string) (protocol.FileList, error) {
	var res protocol.FileList
	ch, forget, err := c.ask(protocol.MsgFileList, protocol.FileListRequest{Path: path})
	if err != nil {
		return res, err
	}
	defer forget()
	if err := c.await(context.Background(), ch, &res); err != nil {
		return res, err
	}
	if res.Error != "" {
		return res, errors.New(res.Error)
	}
	return res, nil
}

// DownloadFile copies a file of the computer into w, a few pieces in flight at once, calling
// progress (may be nil) as it goes. It returns the file's size.
func (c *Client) DownloadFile(ctx context.Context, path string, w io.Writer, progress func(got, total int64)) (int64, error) {
	type flight struct {
		ch     <-chan protocol.Envelope
		forget func()
	}
	var queue []flight
	defer func() {
		for _, f := range queue {
			f.forget()
		}
	}()
	var next, got, size int64
	size = -1
	eofAsked := false
	askMore := func() error {
		for len(queue) < fileReadAhead && !eofAsked && (size < 0 || next < size || next == 0) {
			ch, forget, err := c.ask(protocol.MsgFileRead, protocol.FileReadRequest{Path: path, Offset: next, Length: fileReadPiece})
			if err != nil {
				return err
			}
			queue = append(queue, flight{ch, forget})
			next += fileReadPiece
			if size < 0 {
				return nil // the first answer tells the size before more are asked for
			}
			if next >= size {
				eofAsked = true
			}
		}
		return nil
	}
	if err := askMore(); err != nil {
		return 0, err
	}
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		var res protocol.FileReadResult
		err := c.await(ctx, f.ch, &res)
		f.forget()
		if err != nil {
			return got, err
		}
		if res.Error != "" {
			return got, errors.New(res.Error)
		}
		if res.Offset != got {
			return got, errors.New("文件传到一半乱了")
		}
		size = res.Size
		if _, err := w.Write(res.Data); err != nil {
			return got, err
		}
		got += int64(len(res.Data))
		if progress != nil {
			progress(got, size)
		}
		if res.EOF || got >= size {
			return got, nil
		}
		if len(res.Data) == 0 {
			return got, errors.New("文件变短了")
		}
		if err := askMore(); err != nil {
			return got, err
		}
	}
	return got, nil
}

// AnswerOffer tells the computer how taking a file it offered went.
func (c *Client) AnswerOffer(id string, err error) error {
	res := protocol.FileOfferResult{ID: id, OK: err == nil}
	if err != nil {
		res.Error = err.Error()
	}
	return c.sendControl(protocol.MsgFileOfferResult, res)
}

// SendFileTo is SendFile into a folder of the computer instead of ~/Downloads/AnyRemote.
func (c *Client) SendFileTo(uploadID, name, dir string, r io.Reader, size int64) (protocol.FileResult, error) {
	return c.sendFile(uploadID, name, dir, r, size, 0, false)
}

// Wake asks the computer to send Wake-on-LAN packets on its network for another computer there
// (远程唤醒): the packets that went out.
func (c *Client) Wake(targets []protocol.WakeTarget) (int, error) {
	var res protocol.WakeResult
	ch, forget, err := c.ask(protocol.MsgWake, protocol.WakeRequest{Targets: targets})
	if err != nil {
		return 0, err
	}
	defer forget()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.await(ctx, ch, &res); err != nil {
		return 0, err
	}
	if res.Error != "" {
		return res.Sent, errors.New(res.Error)
	}
	return res.Sent, nil
}
