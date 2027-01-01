package mobilecore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"anyremote/internal/sshconn"
)

// SSH: terminals on servers that don't run SnowRemote. The phone signs in with a key of its own
// (SSHPublicKey, for the server's authorized_keys) or a password; a server's key is trusted once
// the user has checked its fingerprint. One SSH terminal is open at a time, beside the computer's.

// SSHHost is a server as the apps see it.
type sshHostJSON struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Addr   string `json:"addr"`
	Port   int    `json:"port"`
	User   string `json:"user"`
	Auth   string `json:"auth"`   // "key", "private" or "password"
	Label  string `json:"label"`  // the name, or user@addr
	Target string `json:"target"` // user@addr[:port]
	Kind   string `json:"kind"`   // "ssh", "vnc" or "rdp"
}

func toJSONHost(h sshconn.Host) sshHostJSON {
	return sshHostJSON{ID: h.ID, Name: h.Name, Addr: h.Addr, Port: h.Port, User: h.User, Auth: h.Auth, Label: h.Label(), Target: h.Target(), Kind: h.Proto()}
}

func (c *Core) sshStore() (*sshconn.Store, error) {
	c.sshMu.Lock()
	defer c.sshMu.Unlock()
	if c.sshSt != nil {
		return c.sshSt, nil
	}
	st, err := sshconn.Open(c.sshDir)
	if err != nil {
		return nil, err
	}
	c.sshSt = st
	return st, nil
}

// SSHHostsJSON is the servers added, by name: [{id, name, addr, port, user, auth, label, target}].
func (c *Core) SSHHostsJSON() string {
	out := []sshHostJSON{}
	if st, err := c.sshStore(); err == nil {
		for _, h := range st.Hosts() {
			out = append(out, toJSONHost(h))
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// SaveSSHHost adds a server, or changes the one with the same id, from {id?, name, addr, port,
// user, auth}; it returns the server as kept, as SSHHostsJSON has it.
func (c *Core) SaveSSHHost(hostJSON string) (string, error) {
	return c.SaveSSHHostWithKey(hostJSON, "", "")
}

// SSHKeyVault is device-only storage provided by the mobile app.
type SSHKeyVault interface {
	ReadKey(slot string) string
	WriteKey(slot, value string) bool
}

func (c *Core) SetSSHKeyVault(v SSHKeyVault) {
	if st, err := c.sshStore(); err == nil {
		st.SetKeyVault(v)
	}
}

// SaveSSHHostWithKey keeps private input separate from serializable server settings.
func (c *Core) SaveSSHHostWithKey(hostJSON, privateKey, passphrase string) (string, error) {
	var in sshHostJSON
	if err := json.Unmarshal([]byte(hostJSON), &in); err != nil {
		return "", err
	}
	st, err := c.sshStore()
	if err != nil {
		return "", err
	}
	h, err := st.SaveWithPrivateKey(sshconn.Host{ID: in.ID, Name: in.Name, Addr: in.Addr, Port: in.Port, User: in.User, Auth: in.Auth, Kind: in.Kind}, privateKey, passphrase)
	if err != nil {
		switch {
		case errors.Is(err, sshconn.ErrKeyBad):
			return "", errors.New("私钥格式无效，请粘贴完整的 OpenSSH 或 PEM 私钥")
		case errors.Is(err, sshconn.ErrKeyPassphrase):
			return "", errors.New("请输入私钥口令")
		case errors.Is(err, sshconn.ErrKeyPassphraseWrong):
			return "", errors.New("私钥口令不正确")
		case errors.Is(err, sshconn.ErrKeyRequired):
			return "", errors.New("请为当前服务器和用户名提供私钥")
		case errors.Is(err, sshconn.ErrKeyStorage):
			return "", errors.New("无法在本机安全保存私钥")
		case errors.Is(err, sshconn.ErrBadAddr):
			return "", errors.New("地址格式无效。IPv6 携带端口时请使用 [2001:db8::1]:2222 格式")
		case in.Addr == "":
			return "", errors.New("请输入服务器地址")
		case in.User == "":
			return "", errors.New("请输入用户名")
		}
		return "", err
	}
	b, _ := json.Marshal(toJSONHost(h))
	return string(b), nil
}

// RemoveSSHHost forgets a server.
func (c *Core) RemoveSSHHost(id string) {
	if st, err := c.sshStore(); err == nil {
		_ = st.Remove(id)
	}
}

// ForgetSSHHostKey drops the trusted key of a server whose key changed on purpose (reinstalled);
// the next OpenSSH asks about its fingerprint again.
func (c *Core) ForgetSSHHostKey(id string) {
	st, err := c.sshStore()
	if err != nil {
		return
	}
	if h, ok := st.Host(id); ok {
		_ = st.Forget(h)
	}
}

// SSHPublicKey is this phone's key as a line for a server's ~/.ssh/authorized_keys.
func (c *Core) SSHPublicKey() string {
	st, err := c.sshStore()
	if err != nil {
		return ""
	}
	line, _ := st.PublicKey("snowremote@" + c.deviceName)
	return line
}

// InstallSSHPublicKey adds this device's SSH public key to the currently connected SSH server's
// authorized_keys (supporting both OpenSSH and OpenWrt/Dropbear). Returns JSON matching
// sshconn.InstallKeyResult: {ok, already_exists, path, message}.
func (c *Core) InstallSSHPublicKey() string {
	encode := func(r sshconn.InstallKeyResult) string {
		b, _ := json.Marshal(r)
		return string(b)
	}
	s := c.ssh()
	if s == nil {
		return encode(sshconn.InstallKeyResult{Message: "请先连接到 SSH 服务器"})
	}
	pub := c.SSHPublicKey()
	if pub == "" {
		return encode(sshconn.InstallKeyResult{Message: "无法读取本机公钥"})
	}
	res, err := s.InstallPublicKey(pub)
	if err != nil {
		return encode(sshconn.InstallKeyResult{Message: err.Error()})
	}
	return encode(res)
}

// SSHResult is what OpenSSH returns: ok, or a code the app acts on with its message:
//   - "need-password": the server signs in with a password; ask it and open again.
//   - "auth": the server refused the key or the password.
//   - "unknown-host": first time; show fingerprint, and if the user accepts, open again with it as trust.
//   - "host-changed": the server's key isn't the one trusted before (fingerprint is the new one); offer
//     ForgetSSHHostKey only after a clear warning.
//   - "error": anything else (no such host, refused, timed out…).
type sshResult struct {
	OK          bool   `json:"ok"`
	Code        string `json:"code,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Message     string `json:"message,omitempty"`
}

// SSHSink takes what an SSH terminal prints and how its connection is, on goroutines of the core's own.
type SSHSink interface {
	OnOutput(data []byte)
	// OnState: phase is "reconnecting" (attempt from 1), "open" again, or "closed" for good; then
	// result is why, as OpenSSH's result, or "" when the shell exited. It may come before OpenSSH
	// returned.
	OnState(phase string, attempt int, result string)
}

// OpenSSH connects to the server id and opens a shell on a cols × rows terminal, closing the SSH
// terminal open before; what it prints goes to sink. When the connection drops it is made again by
// itself, which sink hears. password is for a password server (or "":
// the one remembered, if any), remember keeps it once it signs in, trust the fingerprint the user
// accepted. It blocks until connected or refused (call it off the main thread) and returns an
// SSHResult as JSON.
func (c *Core) OpenSSH(id, password, trust string, remember bool, cols, rows int, sink SSHSink) string {
	res := func(r sshResult) string { b, _ := json.Marshal(r); return string(b) }
	st, err := c.sshStore()
	if err != nil {
		return res(sshResult{Code: "error", Message: err.Error()})
	}
	h, ok := st.Host(id)
	if !ok {
		return res(sshResult{Code: "error", Message: "未找到该服务器"})
	}
	c.CloseSSH()
	c.sshMu.Lock()
	c.sshGen++
	gen := c.sshGen
	c.sshMu.Unlock()
	texts := sshconn.LinkTexts{Lost: "连接已断开。", Back: "已重新连接。当前为新建终端会话，此前运行的进程未保留。"}
	s, err := st.DialLink(context.Background(), h, sshconn.Options{Password: password, Trust: trust, Remember: remember, Cols: cols, Rows: rows}, texts, func(ls sshconn.LinkState) {
		if sink == nil {
			return
		}
		why := ""
		if ls.Err != nil {
			why = res(sshFailure(h, ls.Err))
		}
		sink.OnState(ls.Phase, ls.Attempt, why)
	})
	if err != nil {
		return res(sshFailure(h, err))
	}
	c.sshMu.Lock()
	if c.sshGen != gen {
		// Closed, or another server opened, while this one was connecting.
		c.sshMu.Unlock()
		_ = s.Close()
		return res(sshResult{Code: "error", Message: "已取消"})
	}
	c.sshS = s
	c.sshPaste = false
	c.sshModeTail = nil
	c.sshMu.Unlock()
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := s.Read(buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				c.noteSSHModes(chunk)
				if sink != nil {
					sink.OnOutput(chunk)
				}
			}
			if err != nil {
				c.sshMu.Lock()
				if c.sshS == s {
					c.sshS = nil
					c.sshPaste = false
					c.sshModeTail = nil
				}
				c.sshMu.Unlock()
				return
			}
		}
	}()
	return res(sshResult{OK: true})
}

// sshFailure is why a server couldn't be reached, or signed in to, as the app acts on it.
func sshFailure(h sshconn.Host, err error) sshResult {
	var unknown *sshconn.UnknownHostError
	var changed *sshconn.HostKeyChangedError
	switch {
	case errors.Is(err, sshconn.ErrKeyRequired):
		return sshResult{Code: "error", Message: "无法读取私钥，请解锁手机或编辑服务器重新导入"}
	case errors.Is(err, sshconn.ErrNeedPassword):
		return sshResult{Code: "need-password", Message: "请输入 " + h.Target() + " 的密码"}
	case errors.Is(err, sshconn.ErrAuth):
		msg := "服务器拒绝了本机密钥：请将公钥添加到服务器的 ~/.ssh/authorized_keys，或在「凭证」中导入对应私钥"
		if h.Auth == "password" {
			msg = "密码错误"
		} else if h.Auth == "private" {
			msg = "服务器拒绝了该私钥，请检查用户名和私钥"
		}
		return sshResult{Code: "auth", Message: msg}
	case errors.As(err, &unknown):
		return sshResult{Code: "unknown-host", Fingerprint: unknown.Fingerprint, Message: "首次连接此服务器，请核对服务器指纹"}
	case errors.As(err, &changed):
		return sshResult{Code: "host-changed", Fingerprint: changed.Now, Message: "该服务器指纹已变更。若服务器未曾重装，可能存在中间人风险，请勿继续连接"}
	}
	return sshResult{Code: "error", Message: "无法连接 " + h.Target() + "：" + err.Error()}
}

// WakeSSH is for when the app comes to the front, or the user asks to reconnect now: a try to
// reconnect is made at once, and a terminal that looks connected is checked.
func (c *Core) WakeSSH() {
	if s := c.ssh(); s != nil {
		s.Wake()
	}
}

// ParseSSHCommand reads an ssh command (or user@host:port) pasted into the add-server form:
// {ok, addr, port, user, key_file}, port 0 and user "" when not said, key_file the name of the key it
// signs in with. When it isn't one ok is false, with a message when that is worth saying.
func ParseSSHCommand(text string) string {
	var r struct {
		OK      bool   `json:"ok"`
		Addr    string `json:"addr"`
		Port    int    `json:"port"`
		User    string `json:"user"`
		KeyFile string `json:"key_file"`
		Message string `json:"message"`
	}
	t, err := sshconn.ParseTarget(text)
	switch {
	case err == nil:
		r.OK, r.Addr, r.Port, r.User, r.KeyFile = true, t.Addr, t.Port, t.User, t.KeyFile
	case errors.Is(err, sshconn.ErrJump):
		r.Message = "暂不支持包含跳板机（ProxyJump）的 SSH 命令"
	}
	raw, _ := json.Marshal(r)
	return string(raw)
}

func (c *Core) ssh() *sshconn.Link {
	c.sshMu.Lock()
	defer c.sshMu.Unlock()
	return c.sshS
}

// SSHWrite types into the SSH terminal.
func (c *Core) SSHWrite(data []byte) {
	if s := c.ssh(); s != nil {
		_, _ = s.Write(data)
	}
}

// SendSSHVoiceText sends transcribed speech into the active SSH terminal, using bracketed paste
// when the remote TUI enabled DECSET 2004 (\x1b[?2004h) and submitting with Enter.
func (c *Core) SendSSHVoiceText(text string) error {
	clean := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)), " ")
	if clean == "" {
		return errors.New("未检测到语音内容")
	}
	c.sshMu.Lock()
	s, paste := c.sshS, c.sshPaste
	c.sshMu.Unlock()
	if s == nil {
		return errors.New("SSH 终端未连接")
	}
	if paste {
		if _, err := s.Write([]byte("\x1b[200~" + clean + "\x1b[201~")); err != nil {
			return err
		}
		time.Sleep(180 * time.Millisecond)
		_, err := s.Write([]byte("\r"))
		return err
	}
	if _, err := s.Write([]byte(clean)); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	_, err := s.Write([]byte("\r"))
	return err
}

func (c *Core) noteSSHModes(chunk []byte) {
	c.sshMu.Lock()
	defer c.sshMu.Unlock()
	buf := chunk
	if len(c.sshModeTail) > 0 {
		buf = make([]byte, 0, len(c.sshModeTail)+len(chunk))
		buf = append(buf, c.sshModeTail...)
		buf = append(buf, chunk...)
	}
	for i := 0; i < len(buf); i++ {
		if buf[i] != 0x1b {
			continue
		}
		rest := buf[i:]
		switch {
		case len(rest) >= 2 && rest[1] == 'c':
			c.sshPaste = false
		case bytes.HasPrefix(rest, []byte("\x1b[?2004h")):
			c.sshPaste = true
		case bytes.HasPrefix(rest, []byte("\x1b[?2004l")):
			c.sshPaste = false
		}
	}
	const keep = 12
	if len(buf) > keep {
		c.sshModeTail = append(c.sshModeTail[:0], buf[len(buf)-keep:]...)
	} else {
		c.sshModeTail = append(c.sshModeTail[:0], buf...)
	}
}

// SSHResize tells the SSH terminal its size in characters.
func (c *Core) SSHResize(cols, rows int) {
	if s := c.ssh(); s != nil {
		_ = s.Resize(cols, rows)
	}
}

// CloseSSH ends the SSH terminal, and drops one still connecting.
func (c *Core) CloseSSH() {
	c.sshMu.Lock()
	s := c.sshS
	c.sshS = nil
	c.sshGen++
	c.sshMu.Unlock()
	if s != nil {
		_ = s.Close()
	}
}

// SSHStatsJSON reads the usage of the open SSH terminal's server (sshconn.Stats), over the same
// connection. It blocks for a round trip: call it off the main thread. CPU and network rates
// come from the change since the call before.
func (c *Core) SSHStatsJSON() string {
	s := c.ssh()
	if s == nil {
		return `{"ok":false,"error":"没有打开的 SSH 终端","cpu":-1}`
	}
	raw, _ := json.Marshal(s.Stats())
	return string(raw)
}

// MARK: - Credentials (the 凭证 page)

// SSHKeysJSON is the keys this phone signs in with: its own first, then those added:
// [{id, name, type, fingerprint, public_key, added}]. The own key's id is "device".
func (c *Core) SSHKeysJSON() string {
	out := []sshconn.Key{}
	if st, err := c.sshStore(); err == nil {
		out = append(out, st.Keys()...)
		for i := range out {
			if out[i].ID == sshconn.DeviceKeyID {
				out[i].PublicKey += " snowremote@" + strings.Join(strings.Fields(c.deviceName), "-")
			}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// AddSSHKey keeps a private key (OpenSSH or PEM text, pasted or from a file) to sign in with;
// passphrase opens a locked one. It returns the key as SSHKeysJSON has it.
func (c *Core) AddSSHKey(name, privateKey, passphrase string) (string, error) {
	st, err := c.sshStore()
	if err != nil {
		return "", err
	}
	k, err := st.AddKey(name, privateKey, passphrase)
	switch {
	case errors.Is(err, sshconn.ErrKeyBad):
		return "", errors.New("私钥格式无效：请粘贴以 -----BEGIN 开头的完整内容")
	case errors.Is(err, sshconn.ErrKeyPassphrase):
		return "", errors.New("该私钥受口令保护，请输入私钥口令")
	case errors.Is(err, sshconn.ErrKeyPassphraseWrong):
		return "", errors.New("私钥口令不正确")
	case err != nil && strings.Contains(err.Error(), "already added"):
		return "", errors.New("该密钥已存在")
	case err != nil && strings.Contains(err.Error(), "own key"):
		return "", errors.New("这是本机默认生成的密钥，无需重复添加")
	case err != nil:
		return "", err
	}
	b, _ := json.Marshal(k)
	return string(b), nil
}

// RemoveSSHKey forgets an added key (not the phone's own).
func (c *Core) RemoveSSHKey(id string) {
	if st, err := c.sshStore(); err == nil && id != sshconn.DeviceKeyID {
		_ = st.RemoveKey(id)
	}
}

// SSHPasswordsJSON is the servers whose password is remembered: [{id, label, target}].
func (c *Core) SSHPasswordsJSON() string {
	type row struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Target string `json:"target"`
	}
	out := []row{}
	if st, err := c.sshStore(); err == nil {
		for _, h := range st.Hosts() {
			if _, ok := st.Password(h.ID); ok {
				out = append(out, row{h.ID, h.Label(), h.Target()})
			}
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// SetSSHPassword remembers a server's password; "" forgets it.
func (c *Core) SetSSHPassword(id, password string) {
	if st, err := c.sshStore(); err == nil {
		_ = st.SetPassword(id, password)
	}
}

// SSHKnownJSON is the servers whose keys this phone trusts: [{server, fingerprint}].
func (c *Core) SSHKnownJSON() string {
	out := []sshconn.Known{}
	if st, err := c.sshStore(); err == nil {
		out = append(out, st.KnownServers()...)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// ForgetSSHKnown drops the trusted key of the server at host:port; the next connection asks
// about its fingerprint again.
func (c *Core) ForgetSSHKnown(server string) {
	if st, err := c.sshStore(); err == nil {
		_ = st.ForgetServer(server)
	}
}
