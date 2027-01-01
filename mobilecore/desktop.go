package mobilecore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"runtime"
	"time"

	"golang.org/x/image/draw"

	"anyremote/internal/protocol"
	"anyremote/internal/remotedesk"
)

// Remote desktops: computers that don't run SnowRemote, shown whole over VNC (macOS Screen Sharing,
// x11vnc, TigerVNC, a Raspberry Pi) and RDP (Windows). They are servers in the SSH list with kind "vnc"
// or "rdp", their passwords kept the same way. One remote desktop is open at a time.

// DesktopSink takes a remote desktop's pictures, JPEG, the newest only, on a goroutine of the core's
// own, and hears when the desktop closes (message says why, "" when CloseDesktop closed it).
type DesktopSink interface {
	OnDesktopFrame(width, height int, seq int64, jpeg []byte)
	OnDesktopClosed(message string)
}

// deskMaxWidth is the widest picture sent to the phone; wider screens are scaled down.
const deskMaxWidth = 1920

// deskInterval is the shortest time between pictures (15 a second).
const deskInterval = 66 * time.Millisecond

// OpenDesktop connects to the VNC or RDP server id and shows its screen through sink, closing the
// remote desktop open before. password is the server's (or "": the one remembered, if any), remember
// keeps it once it signs in. It blocks until connected or refused (call it off the main thread) and
// returns JSON {ok, code, message, width, height}: code "need-password", "auth" or "error", like
// OpenSSH's.
func (c *Core) OpenDesktop(id, password string, remember bool, sink DesktopSink) string {
	return c.OpenDesktopSized(id, password, remember, sink, 0, 0)
}

// OpenDesktopSized supplies an initial RDP resolution, including for servers
// without a display-control channel. VNC always starts at the server's size.
func (c *Core) OpenDesktopSized(id, password string, remember bool, sink DesktopSink, width, height int) string {
	if !validDesktopSize(width, height) {
		width, height = 1280, 800
	}
	type result struct {
		OK          bool   `json:"ok"`
		Code        string `json:"code,omitempty"`
		Message     string `json:"message,omitempty"`
		Width       int    `json:"width,omitempty"`
		Height      int    `json:"height,omitempty"`
		SessionID   int64  `json:"sessionId"`
		HasPassword bool   `json:"hasPassword,omitempty"`
	}
	res := func(r result) string { b, _ := json.Marshal(r); return string(b) }
	st, err := c.sshStore()
	if err != nil {
		return res(result{Code: "error", Message: err.Error()})
	}
	h, ok := st.Host(id)
	if !ok {
		return res(result{Code: "error", Message: "未找到该服务器"})
	}
	if password == "" {
		password, _ = st.Password(h.ID)
	}
	c.CloseDesktop()
	c.deskMu.Lock()
	c.deskGen++
	gen := c.deskGen
	c.deskMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s, err := remotedesk.Dial(ctx, h, password, remotedesk.Options{Width: width, Height: height, Name: c.deviceName})
	if err != nil {
		who := h.Label()
		switch {
		case errors.Is(err, remotedesk.ErrNeedPassword):
			return res(result{Code: "need-password", Message: "请输入 " + who + " 的密码"})
		case errors.Is(err, remotedesk.ErrAuth):
			msg := "用户名或密码错误"
			if h.User == "" {
				msg = "密码错误"
			}
			return res(result{Code: "auth", Message: msg})
		case errors.Is(err, remotedesk.ErrNoSecurity):
			return res(result{Code: "error", Message: "暂不支持 " + who + " 所要求的认证方式"})
		case errors.Is(err, remotedesk.ErrOldSecurity):
			return res(result{Code: "error", Message: who + " 仅支持旧版 RDP 加密，请在 Windows 远程桌面设置中启用「要求使用网络级别身份验证」"})
		case errors.Is(err, remotedesk.ErrNotDesktop):
			return res(result{Code: "error", Message: who + " 是 SSH 服务器"})
		}
		return res(result{Code: "error", Message: "无法连接 " + h.Target() + "：" + err.Error()})
	}
	if remember && password != "" {
		_ = st.SetPassword(h.ID, password)
	}
	c.deskMu.Lock()
	if c.deskGen != gen {
		c.deskMu.Unlock()
		_ = s.Close()
		return res(result{Code: "error", Message: "已取消"})
	}
	c.desk, c.deskAddr = s, h.HostPort()
	c.deskDisplay = &desktopDisplay{vnc: h.Proto() == "vnc"}
	c.deskDisplay.originalW, c.deskDisplay.originalH = s.Size()
	// Only Android still offers password entry after login.
	if runtime.GOOS == "android" {
		c.deskPassword = password
	}
	c.deskMu.Unlock()

	p := &deskPump{s: s, sink: sink, kick: make(chan struct{}, 1), done: make(chan struct{})}
	go p.loop()
	go func() {
		err := s.Run(p.changed)
		close(p.done)
		c.deskMu.Lock()
		mine := c.desk == s
		if mine {
			c.desk, c.deskAddr, c.deskPassword = nil, "", ""
		}
		c.deskMu.Unlock()
		if sink != nil {
			msg := ""
			if mine && err != nil {
				msg = "连接已断开：" + err.Error()
			}
			sink.OnDesktopClosed(msg)
		}
	}()
	w, hh := s.Size()
	return res(result{OK: true, Width: w, Height: hh, SessionID: int64(gen), HasPassword: runtime.GOOS == "android" && password != ""})
}

// DesktopTypePassword types the active session's login password into the focused remote field
// (for unlocking a VNC lock screen or filling secondary OS auth prompts).
// The caller runs this off the UI thread and passes the sessionId from OpenDesktop
// so a delayed request can never type into a replacement connection.
func (c *Core) DesktopTypePassword(sessionID int64, submit bool) bool {
	c.deskMu.Lock()
	s, pwd, gen := c.desk, c.deskPassword, c.deskGen
	c.deskMu.Unlock()
	if s == nil || pwd == "" || sessionID != int64(gen) {
		return false
	}
	return remotedesk.TypePassword(s, pwd, submit)
}

// DesktopEnterPassword sends a manually entered, single-use OS password.
// It never reads or updates the saved connection credential.
func (c *Core) DesktopEnterPassword(sessionID int64, password string, submit bool) bool {
	c.deskMu.Lock()
	s, gen := c.desk, c.deskGen
	c.deskMu.Unlock()
	if s == nil || sessionID != int64(gen) {
		return false
	}
	return remotedesk.TypePassword(s, password, submit)
}

// DesktopInput sends a click, drag, scroll, key or text to the open remote desktop: a
// protocol.InputEvent as JSON, coordinates relative to the screen (0–1). Scroll deltas are in
// wheel notches, positive down.
func (c *Core) DesktopInput(eventJSON string) {
	c.deskMu.Lock()
	s := c.desk
	c.deskMu.Unlock()
	var ev protocol.InputEvent
	if s != nil && json.Unmarshal([]byte(eventJSON), &ev) == nil {
		s.Input(ev)
	}
}

// CloseDesktop closes the open remote desktop, if any.
func (c *Core) CloseDesktop() {
	c.deskMu.Lock()
	s, display := c.desk, c.deskDisplay
	c.deskDisplay = nil
	c.desk, c.deskAddr, c.deskPassword = nil, "", ""
	c.deskGen++
	c.deskMu.Unlock()
	if s != nil {
		if display != nil && display.vnc {
			display.restore(s)
		}
		_ = s.Close()
	}
}

// deskPump turns screen changes into JPEG pictures, at most every deskInterval.
type deskPump struct {
	s    remotedesk.Session
	sink DesktopSink
	kick chan struct{}
	done chan struct{}
	seq  int64
}

func (p *deskPump) changed() {
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

func (p *deskPump) loop() {
	for {
		select {
		case <-p.done:
			return
		case <-p.kick:
		}
		if b, w, h := deskJPEG(p.s); b != nil && p.sink != nil {
			p.seq++
			p.sink.OnDesktopFrame(w, h, p.seq, b)
		}
		select {
		case <-p.done:
			return
		case <-time.After(deskInterval):
		}
	}
}

// deskJPEG encodes the screen, scaled to deskMaxWidth at most.
func deskJPEG(s remotedesk.Session) ([]byte, int, int) {
	var img image.Image
	s.Snapshot(func(fb *image.RGBA) {
		w, h := fb.Rect.Dx(), fb.Rect.Dy()
		if w == 0 || h == 0 {
			return
		}
		if w > deskMaxWidth {
			dst := image.NewRGBA(image.Rect(0, 0, deskMaxWidth, h*deskMaxWidth/w))
			draw.ApproxBiLinear.Scale(dst, dst.Rect, fb, fb.Rect, draw.Src, nil)
			img = dst
		} else {
			cp := image.NewRGBA(fb.Rect)
			copy(cp.Pix, fb.Pix)
			img = cp
		}
	})
	if img == nil {
		return nil, 0, 0
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: 75}) != nil {
		return nil, 0, 0
	}
	return buf.Bytes(), img.Bounds().Dx(), img.Bounds().Dy()
}
