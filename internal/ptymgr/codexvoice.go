package ptymgr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/gorilla/websocket"
)

// Speech for Codex. Its screen takes only typing, but its app server takes recordings (localAudio,
// for the models that hear). So a Codex session here is an app server of its own on a private
// socket with Codex's screen connected to it (codex --remote): a recording handed to the server
// becomes a message in the conversation on the screen.

// ErrCantHear: the session's agent, or the model picked in it, takes no sound. Send text instead.
var ErrCantHear = errors.New("这个会话听不了声音")

const (
	codexServerStart = 5 * time.Second
	codexCallTimeout = 15 * time.Second
)

type codexServer struct {
	dir   string // private: the socket and the recordings
	sock  string
	stdin io.Closer // the server ends when this closes, so it never outlives SnowRemote
	done  chan struct{}
}

// startCodexServer runs codex's app server in cwd. An error means this codex can't (an older
// version, say) and should run plainly.
func startCodexServer(codex, cwd string) (*codexServer, error) {
	if runtime.GOOS == "windows" {
		return nil, errors.New("no unix sockets for codex here")
	}
	env := enrichedEnv()
	ctx, cancel := context.WithTimeout(context.Background(), codexServerStart)
	defer cancel()
	help := exec.CommandContext(ctx, codex, "--help")
	help.Env = env
	out, err := help.Output()
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(out, []byte("--remote ")) || !bytes.Contains(out, []byte("unix://PATH")) {
		return nil, errors.New("this codex has no --remote")
	}

	// Under /tmp: a unix socket's path has room for only about 100 characters.
	dir, err := os.MkdirTemp("/tmp", "anyremote-codex-") // 0700
	if err != nil {
		return nil, err
	}
	s := &codexServer{dir: dir, sock: filepath.Join(dir, "s"), done: make(chan struct{})}
	cmd := exec.Command("/bin/sh", "-c",
		`"$0" app-server --listen "unix://$1" </dev/null >/dev/null 2>&1 & p=$!; read _; kill $p 2>/dev/null; wait $p; rm -rf "$2"`, codex, s.sock, dir) // the shell cleans up even when SnowRemote is killed
	cmd.Dir = cwd // the screen takes its folder from the server
	cmd.Env = env
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	s.stdin = in
	go func() {
		_ = cmd.Wait()
		_ = os.RemoveAll(dir)
		close(s.done)
	}()
	for {
		if conn, err := net.Dial("unix", s.sock); err == nil {
			_ = conn.Close()
			return s, nil
		}
		select {
		case <-ctx.Done():
			s.Close()
			return nil, errors.New("codex's app server didn't start")
		case <-time.After(30 * time.Millisecond):
		}
	}
}

// Close ends the server and removes its folder, recordings included.
func (s *codexServer) Close() { _ = s.stdin.Close() }

// sendVoice says a recording (m4a or wav) in the conversation on the screen.
func (s *codexServer) sendVoice(data []byte, ext string) error {
	c, err := s.dial()
	if err != nil {
		return err
	}
	defer c.ws.Close()

	thread, model, err := c.currentThread()
	if err != nil {
		return err
	}
	if !c.hears(model) {
		return ErrCantHear
	}
	f, err := os.CreateTemp(s.dir, "voice-*"+ext) // 0600; kept while the session lasts
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = c.call("turn/start", map[string]any{
			"threadId": thread,
			"input":    []any{map[string]any{"type": "localAudio", "path": f.Name()}},
		}, nil)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

type codexConn struct {
	ws *websocket.Conn
	n  int
}

func (s *codexServer) dial() (*codexConn, error) {
	d := websocket.Dialer{
		HandshakeTimeout: 5 * time.Second,
		NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", s.sock)
		},
	}
	ws, _, err := d.Dial("ws://localhost/", nil)
	if err != nil {
		return nil, fmt.Errorf("Codex 没有回应：%w", err)
	}
	c := &codexConn{ws: ws}
	err = c.call("initialize", map[string]any{
		"clientInfo":   map[string]any{"name": "anyremote", "title": "SnowRemote", "version": "1"},
		"capabilities": map[string]any{"experimentalApi": true},
	}, nil)
	if err == nil {
		err = ws.WriteJSON(map[string]any{"method": "initialized"})
	}
	if err != nil {
		_ = ws.Close()
		return nil, err
	}
	return c, nil
}

func (c *codexConn) call(method string, params, result any) error {
	c.n++
	_ = c.ws.SetWriteDeadline(time.Now().Add(codexCallTimeout))
	_ = c.ws.SetReadDeadline(time.Now().Add(codexCallTimeout))
	if err := c.ws.WriteJSON(map[string]any{"id": c.n, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := c.ws.ReadJSON(&m); err != nil {
			return fmt.Errorf("Codex 没有回应：%w", err)
		}
		if m.Method != "" || string(m.ID) != fmt.Sprint(c.n) {
			continue // news about the conversation, or a question the screen answers
		}
		if m.Error != nil {
			return errors.New("Codex：" + m.Error.Message)
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(m.Result, result)
	}
}

// currentThread is the conversation on the screen: the newest loaded one that isn't a helper
// agent's (/new starts another).
func (c *codexConn) currentThread() (id, model string, err error) {
	var loaded struct {
		Data []string `json:"data"`
	}
	if err := c.call("thread/loaded/list", map[string]any{}, &loaded); err != nil {
		return "", "", err
	}
	var newest int64 = -1
	for _, tid := range loaded.Data {
		var r struct {
			Thread struct {
				Model     string          `json:"model"`
				Parent    string          `json:"parentThreadId"`
				CreatedAt int64           `json:"createdAt"`
				Source    json.RawMessage `json:"source"`
			} `json:"thread"`
		}
		if c.call("thread/read", map[string]any{"threadId": tid}, &r) != nil {
			continue
		}
		if r.Thread.Parent != "" || bytes.Contains(r.Thread.Source, []byte("subAgent")) {
			continue
		}
		// Thread ids are UUIDv7: of two made in the same second the later sorts higher.
		if r.Thread.CreatedAt > newest || (r.Thread.CreatedAt == newest && tid > id) {
			id, model, newest = tid, r.Thread.Model, r.Thread.CreatedAt
		}
	}
	if id == "" {
		return "", "", errors.New("Codex 还没准备好，稍等再说一次")
	}
	return id, model, nil
}

// hears says whether the model takes sound. When Codex can't say, it's worth trying.
func (c *codexConn) hears(model string) bool {
	var r struct {
		Data []struct {
			Model   string   `json:"model"`
			Input   []string `json:"inputModalities"`
			Default bool     `json:"isDefault"`
		} `json:"data"`
	}
	if c.call("model/list", map[string]any{"includeHidden": true}, &r) != nil {
		return true
	}
	for _, m := range r.Data {
		if m.Model == model || (model == "" && m.Default) {
			return slices.Contains(m.Input, "audio")
		}
	}
	return true
}
