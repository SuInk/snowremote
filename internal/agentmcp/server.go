package agentmcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
)

// ProtocolVersion is the MCP version this server speaks when the client doesn't name one it knows.
const ProtocolVersion = "2025-06-18"

var knownVersions = map[string]bool{"2024-11-05": true, "2025-03-26": true, "2025-06-18": true}

// Caller runs a tool call on the agent screen: the host, or a fake in tests.
type Caller interface {
	Call(ctx context.Context, req CallRequest) (CallResult, error)
}

// SocketCaller passes calls to the host over its local socket.
type SocketCaller struct {
	Path   string
	client *http.Client
	once   sync.Once
}

func (c *SocketCaller) Call(ctx context.Context, req CallRequest) (CallResult, error) {
	c.once.Do(func() {
		c.client = &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", c.Path)
			},
		}} // no timeout: a paused agent waits as long as the pause lasts
	})
	body, _ := json.Marshal(req)
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://anyremote"+CallPath, bytes.NewReader(body))
	if err != nil {
		return CallResult{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(hr)
	if err != nil {
		return CallResult{}, fmt.Errorf("连不上 AnyRemote（%v）：请先在这台 Mac 上打开 AnyRemote", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return CallResult{}, fmt.Errorf("AnyRemote 回答 %s：%s", resp.Status, bytes.TrimSpace(msg))
	}
	var res CallResult
	return res, json.NewDecoder(resp.Body).Decode(&res)
}

// Tool is one MCP tool's description.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var (
	num = func(desc string) map[string]any { return map[string]any{"type": "number", "description": desc} }
	str = func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
)

// Tools are the agent screen's tools. Every one acts on the agent screen only: a screen of its
// own beside the person's, so their cursor and keyboard aren't touched.
var Tools = []Tool{
	{"screenshot", "Take a screenshot of the agent screen (a separate virtual display just for you, 1440×900 points; screenshot pixels equal points). Use it to see the result of each action. The menu bar at its top shows whatever app macOS has active, not necessarily one on the agent screen.", obj(map[string]any{})},
	{"click", "Click at a point on the agent screen. Coordinates are points from the screen's top-left corner, as in the screenshot. The click is done through Accessibility when there is a control there (button, link, text field, list row), else sent to the app under the point; the user's cursor does not move. The result says how it was done and whether the screen changed. Chrome and Electron apps ignore background clicks in their web content: there the real cursor is borrowed for an instant automatically. If a click had no effect, retry with borrow: true.", obj(map[string]any{
		"x":      num("X, points from the left edge"),
		"y":      num("Y, points from the top edge"),
		"button": map[string]any{"type": "string", "enum": []string{"left", "right"}, "description": "Mouse button, left by default"},
		"double": map[string]any{"type": "boolean", "description": "Double-click"},
		"borrow": map[string]any{"type": "boolean", "description": "Borrow the user's real cursor for this click (it jumps there and straight back). Use only when a normal click had no effect."},
	}, "x", "y")},
	{"scroll", "Scroll the content under a point on the agent screen. dy > 0 scrolls down (shows what is further below), dx > 0 scrolls right. Pixels.", obj(map[string]any{
		"x": num("X of the point to scroll at"), "y": num("Y of the point to scroll at"),
		"dx": map[string]any{"type": "integer", "description": "Horizontal pixels"},
		"dy": map[string]any{"type": "integer", "description": "Vertical pixels"},
	}, "x", "y")},
	{"type", "Type text into the app last clicked or opened on the agent screen (click a text field first). The result says whether the text was read back in the field. In Chrome and Electron apps the text is typed for real with the app made active for an instant, and a newline (\\n) presses Return, so \"example.com\\n\" types an address and opens it.", obj(map[string]any{
		"text": str("The text to type"),
	}, "text")},
	{"key", "Press a key or a shortcut in the app last clicked or opened on the agent screen, e.g. key \"return\", or key \"l\" with modifiers [\"cmd\"]. Names: return, tab, space, backspace, delete, escape, up, down, left, right, home, end, pageup, pagedown, f1–f12, or one character. Chrome and Electron apps only take keys while active: for them the app is made active for an instant and the user's app gets the focus straight back. If a key had no effect, retry with borrow: true. To close a window use close_window rather than cmd+w.", obj(map[string]any{
		"key":       str("Key name or a single character"),
		"modifiers": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"cmd", "ctrl", "alt", "shift"}}},
		"borrow":    map[string]any{"type": "boolean", "description": "Make the app active for this key (the user's focus is taken for an instant)."},
	}, "key")},
	{"open_app", "Open an app and put a window of it on the agent screen, in front of the other windows there, without bringing it in front of the user. Name as in /Applications (\"Safari\", \"Google Chrome\"), a bundle ID, or a path. If the app is already running it is asked for a new window.", obj(map[string]any{
		"name": str("App name, bundle ID or path"),
	}, "name")},
	{"list_windows", "List the windows on the agent screen, front to back, with their window_id and positions.", obj(map[string]any{})},
	{"wait", "Wait, e.g. for a page to load. With until_stable, wait until the agent screen stops changing (at most seconds) and return a screenshot.", obj(map[string]any{
		"seconds":      num("Seconds to wait, at most 30 (default 1)"),
		"until_stable": map[string]any{"type": "boolean", "description": "Stop as soon as the screen has stopped changing, and return a screenshot"},
	})},
	{"close_window", "Close a window on the agent screen with its close button. window_id from list_windows.", obj(map[string]any{
		"window_id": map[string]any{"type": "integer", "description": "The window, from list_windows"},
	}, "window_id")},
	{"quit_app", "Quit an app whose windows are all on the agent screen (an app the user also has windows of on their own screen is not quit; close its window instead).", obj(map[string]any{
		"name": str("App name or bundle ID"),
	}, "name")},
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Serve speaks MCP (JSON-RPC, one message a line) on in and out until in ends. Tool calls run one
// at a time, in order, as an agent makes them; ping and the rest answer at once.
func Serve(ctx context.Context, in io.Reader, out io.Writer, caller Caller, version string) error {
	var wmu sync.Mutex
	write := func(m rpcMessage) {
		m.JSONRPC = "2.0"
		b, _ := json.Marshal(m)
		wmu.Lock()
		out.Write(append(b, '\n'))
		wmu.Unlock()
	}
	calls := make(chan rpcMessage, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for m := range calls {
			write(rpcMessage{ID: m.ID, Result: callTool(ctx, caller, m.Params)})
		}
	}()
	defer func() {
		close(calls)
		<-done
	}()

	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var m rpcMessage
		if err := json.Unmarshal(line, &m); err != nil {
			write(rpcMessage{ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
			continue
		}
		if len(m.ID) == 0 { // a notification: nothing to answer
			continue
		}
		switch m.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(m.Params, &p)
			v := ProtocolVersion
			if knownVersions[p.ProtocolVersion] {
				v = p.ProtocolVersion
			}
			write(rpcMessage{ID: m.ID, Result: map[string]any{
				"protocolVersion": v,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "anyremote", "title": "AnyRemote 代理屏", "version": version},
				"instructions": "These tools work on the AnyRemote agent screen: a separate virtual display on the user's Mac, just for you. " +
					"Take a screenshot first, then click/type/key using the screenshot's coordinates. " +
					"Use open_app to put an app on the agent screen. The user can pause you from their phone; calls then wait until they resume.",
			}})
		case "ping":
			write(rpcMessage{ID: m.ID, Result: map[string]any{}})
		case "tools/list":
			write(rpcMessage{ID: m.ID, Result: map[string]any{"tools": Tools}})
		case "tools/call":
			calls <- m
		default:
			write(rpcMessage{ID: m.ID, Error: &rpcError{-32601, "method not found: " + m.Method}})
		}
	}
	return sc.Err()
}

// callTool runs a tools/call and makes its MCP result (an error result rather than an RPC error,
// so the agent sees what went wrong).
func callTool(ctx context.Context, caller Caller, params json.RawMessage) map[string]any {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return toolError("bad params: " + err.Error())
	}
	known := false
	for _, t := range Tools {
		known = known || t.Name == p.Name
	}
	if !known {
		return toolError("unknown tool: " + p.Name)
	}
	res, err := caller.Call(ctx, CallRequest{Tool: p.Name, Args: p.Arguments})
	if err != nil {
		return toolError(err.Error())
	}
	if res.Error != "" {
		return toolError(res.Error)
	}
	var content []map[string]any
	if len(res.JPEG) > 0 {
		content = append(content, map[string]any{"type": "image", "mimeType": "image/jpeg", "data": base64.StdEncoding.EncodeToString(res.JPEG)})
	}
	if res.Text != "" || len(content) == 0 {
		content = append(content, map[string]any{"type": "text", "text": res.Text})
	}
	return map[string]any{"content": content}
}

func toolError(msg string) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": msg}}, "isError": true}
}
