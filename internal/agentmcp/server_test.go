package agentmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type fakeCaller struct {
	got []CallRequest
	res CallResult
	err error
}

func (f *fakeCaller) Call(_ context.Context, req CallRequest) (CallResult, error) {
	f.got = append(f.got, req)
	return f.res, f.err
}

// run feeds lines to Serve and returns its answers by id.
func run(t *testing.T, c Caller, lines ...string) map[string]map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, c, "test"); err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("bad line %q: %v", l, err)
		}
		if m["jsonrpc"] != "2.0" {
			t.Fatalf("no jsonrpc 2.0: %s", l)
		}
		id, _ := json.Marshal(m["id"])
		got[string(id)] = m
	}
	return got
}

func TestInitializeAndList(t *testing.T) {
	got := run(t, &fakeCaller{},
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"x","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":"a","method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"nope"}`,
		`not json`,
	)
	if len(got) != 4 {
		t.Fatalf("want 4 answers (no answer to a notification), got %d: %v", len(got), got)
	}
	init := got["1"]["result"].(map[string]any)
	if init["protocolVersion"] != "2025-03-26" {
		t.Fatalf("version: %v", init["protocolVersion"])
	}
	tools := got[`"a"`]["result"].(map[string]any)["tools"].([]any)
	names := map[string]bool{}
	for _, tl := range tools {
		m := tl.(map[string]any)
		names[m["name"].(string)] = true
		if m["inputSchema"].(map[string]any)["type"] != "object" {
			t.Fatalf("%v: schema isn't an object", m["name"])
		}
	}
	for _, n := range []string{"screenshot", "click", "scroll", "type", "key", "open_app", "list_windows", "wait", "close_window", "quit_app"} {
		if !names[n] {
			t.Errorf("tool %s missing", n)
		}
	}
	if got["3"]["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatal("unknown method should be -32601")
	}
	if got["null"]["error"].(map[string]any)["code"].(float64) != -32700 {
		t.Fatal("bad json should be -32700")
	}
}

func TestToolCalls(t *testing.T) {
	c := &fakeCaller{res: CallResult{JPEG: []byte{1, 2, 3}, Text: "代理屏截图"}}
	got := run(t, c, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"screenshot","arguments":{}}}`)
	content := got["1"]["result"].(map[string]any)["content"].([]any)
	if len(content) != 2 || content[0].(map[string]any)["type"] != "image" || content[0].(map[string]any)["data"] != "AQID" {
		t.Fatalf("screenshot content: %v", content)
	}
	if len(c.got) != 1 || c.got[0].Tool != "screenshot" {
		t.Fatalf("caller got %+v", c.got)
	}

	c = &fakeCaller{res: CallResult{Error: "这个位置没有窗口"}}
	got = run(t, c,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"click","arguments":{"x":1,"y":2}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"rm_rf","arguments":{}}}`)
	if got["1"]["result"].(map[string]any)["isError"] != true {
		t.Fatalf("a failed call is an error result: %v", got["1"])
	}
	if string(c.got[0].Args) != `{"x":1,"y":2}` {
		t.Fatalf("args: %s", c.got[0].Args)
	}
	if len(c.got) != 1 || got["2"]["result"].(map[string]any)["isError"] != true {
		t.Fatal("an unknown tool never reaches the host")
	}

	c = &fakeCaller{err: errors.New("连不上 AnyRemote")}
	got = run(t, c, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"key","arguments":{"key":"a"}}}`)
	if !strings.Contains(got["1"]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string), "连不上") {
		t.Fatalf("host down: %v", got["1"])
	}
}
