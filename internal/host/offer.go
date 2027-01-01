package host

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
)

// Files this computer sends a connected device. It only tells of the file: the device reads it a
// piece at a time, as one it picked in 电脑文件, so a big one never crowds out the picture or input.

// offerQuiet is how long the device may read nothing of a file before it counts as not taken.
const offerQuiet = 45 * time.Second

var (
	ErrDeviceAway   = errors.New("目标设备当前未连接到这台电脑")
	ErrDeviceTooOld = errors.New("目标设备上的 SnowRemote 版本过低，请先更新")
)

// offers is the file on its way to one device. They go one after another.
type offers struct {
	turn sync.Mutex // held while one is under way

	mu     sync.Mutex
	seq    int
	id     string
	path   string
	lastAt time.Time
	done   chan protocol.FileOfferResult
}

func (o *offers) beingRead(path string) {
	o.mu.Lock()
	if o.id != "" && path == o.path {
		o.lastAt = time.Now()
	}
	o.mu.Unlock()
}

func (o *offers) answered(res protocol.FileOfferResult) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.id != "" && res.ID == o.id {
		o.id = ""
		o.done <- res
	}
}

// CanSendTo is whether deviceID is connected and takes files; the error says why not.
func (s *Server) CanSendTo(deviceID string) error {
	_, err := s.fileTaker(deviceID)
	return err
}

// fileTaker is the device's newest connection that takes files.
func (s *Server) fileTaker(deviceID string) (*clientConn, error) {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	err := ErrDeviceAway
	var best *clientConn
	for c := range s.clients {
		if !c.authed || c.deviceID != deviceID {
			continue
		}
		if !c.takesFiles {
			err = ErrDeviceTooOld
			continue
		}
		if best == nil || c.connectedAt.After(best.connectedAt) {
			best = c
		}
	}
	if best == nil {
		return nil, err
	}
	return best, nil
}

// SendFile sends the file at path to a connected device, and returns once the device has it.
func (s *Server) SendFile(ctx context.Context, deviceID, path string) error {
	path, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	st, err := os.Stat(path)
	if err != nil {
		return errors.New(fileError(err))
	}
	if !st.Mode().IsRegular() {
		return errors.New("只能发送文件，不能发送文件夹")
	}
	c, err := s.fileTaker(deviceID)
	if err != nil {
		return err
	}
	o := &c.offers
	o.turn.Lock()
	defer o.turn.Unlock()

	done := make(chan protocol.FileOfferResult, 1)
	o.mu.Lock()
	o.seq++
	id := fmt.Sprintf("o%d", o.seq)
	o.id, o.path, o.lastAt, o.done = id, path, time.Now(), done
	o.mu.Unlock()
	defer func() {
		o.mu.Lock()
		o.id = ""
		o.mu.Unlock()
	}()
	env, err := protocol.NewEnvelope(protocol.MsgFileOffer, "", protocol.FileOffer{ID: id, Name: filepath.Base(path), Size: st.Size(), Path: path, Tailnet: tailnet.Current().IPs})
	if err != nil {
		return err
	}
	if err := c.sendEnvelope(env); err != nil {
		return err
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case res := <-done:
			if !res.OK {
				if res.Error == "" {
					res.Error = "目标设备未能接收该文件"
				}
				return errors.New(res.Error)
			}
			return nil
		case <-c.closed:
			return errors.New("连接已断开，文件传输未完成")
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
			o.mu.Lock()
			quiet := time.Since(o.lastAt)
			o.mu.Unlock()
			if quiet > offerQuiet {
				return errors.New("目标设备响应超时")
			}
		}
	}
}
