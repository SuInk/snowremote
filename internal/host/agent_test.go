package host

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"anyremote/internal/agentmcp"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

func TestAgentGateHoldsCallsWhilePaused(t *testing.T) {
	var g agentGate
	if err := g.Wait(context.Background(), nil); err != nil {
		t.Fatalf("not paused: %v", err)
	}
	if !g.SetPaused(true) || g.SetPaused(true) {
		t.Fatal("SetPaused should report only a change")
	}
	done := make(chan error, 1)
	go func() { done <- g.Wait(context.Background(), nil) }()
	select {
	case <-done:
		t.Fatal("a call went through a pause")
	case <-time.After(50 * time.Millisecond):
	}
	if g.Waiting() != 1 {
		t.Fatalf("waiting = %d, want 1", g.Waiting())
	}
	g.SetPaused(false)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("resume didn't let the call go")
	}
	if g.Waiting() != 0 {
		t.Fatalf("waiting = %d after resume", g.Waiting())
	}

	// A call given up while paused ends with its context's error.
	g.SetPaused(true)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	if err := g.Wait(ctx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled wait: %v", err)
	}
}

func TestAgentStatus(t *testing.T) {
	now := time.Now()
	cases := []struct {
		inFlight int
		last     time.Time
		paused   bool
		want     protocol.AIStatus
	}{
		{0, time.Time{}, false, ""},
		{1, time.Time{}, false, protocol.AIWorking},
		{0, now.Add(-2 * time.Second), false, protocol.AIWorking},
		{0, now.Add(-agentIdleAfter - time.Second), false, protocol.AIIdle},
		{1, now.Add(-time.Minute), true, protocol.AIIdle}, // held by the pause: not working
	}
	for i, c := range cases {
		if got := agentStatus(c.inFlight, c.last, now, c.paused); got != c.want {
			t.Errorf("case %d: %q, want %q", i, got, c.want)
		}
	}
}

// fakeAgentScreen records what the tools asked of it. Its screen is one grey picture whose shade
// moves when an action has an effect (effect), so the tools' before/after check can see it.
type fakeAgentScreen struct {
	on     bool
	calls  []string
	err    error
	effect bool
	shade  uint8
	hit    platform.AgentHit
	reuse  bool
}

func (f *fakeAgentScreen) act(name string) {
	f.calls = append(f.calls, name)
	if f.effect {
		f.shade += 60
	}
}

func (f *fakeAgentScreen) StartAgentScreen(w, h int) (uint32, error) {
	f.on = true
	f.calls = append(f.calls, "start")
	return 5 | protocol.DisplayStreamFlag, nil
}
func (f *fakeAgentScreen) StopAgentScreen() { f.on = false }
func (f *fakeAgentScreen) AgentScreenID() uint32 {
	if f.on {
		return 5 | protocol.DisplayStreamFlag
	}
	return 0
}
func (f *fakeAgentScreen) AgentScreenshot(int) ([]byte, int, int, error) {
	return greyJPEG(f.shade), 160, 100, nil
}
func (f *fakeAgentScreen) AgentClick(x, y float64, b, n int, borrow bool) (platform.AgentHit, error) {
	f.act(fmt.Sprintf("click borrow=%v", borrow))
	return f.hit, f.err
}
func (f *fakeAgentScreen) AgentScroll(x, y float64, dx, dy int) (platform.AgentHit, error) {
	f.act("scroll")
	return f.hit, f.err
}
func (f *fakeAgentScreen) AgentKey(k string, m []string, borrow bool) (platform.AgentHit, error) {
	f.act("key:" + k)
	return f.hit, f.err
}
func (f *fakeAgentScreen) AgentType(s string) (platform.AgentHit, error) {
	f.act("type:" + s)
	return f.hit, f.err
}
func (f *fakeAgentScreen) AgentOpenApp(n string) (platform.AgentHit, error) {
	f.act("open:" + n)
	return platform.AgentHit{App: n, Moved: 1, OnTop: true, BorrowedFocus: true, Reused: f.reuse}, f.err
}
func (f *fakeAgentScreen) AgentWindows() ([]platform.AgentWindow, error) {
	return []platform.AgentWindow{{WindowID: 42, App: "Safari", Title: "首页", Width: 800, Height: 600}}, nil
}
func (f *fakeAgentScreen) AgentCloseWindow(id uint32) (platform.AgentHit, error) {
	f.act(fmt.Sprintf("close:%d", id))
	return platform.AgentHit{App: "Safari", Title: "首页", Closed: true}, f.err
}
func (f *fakeAgentScreen) AgentQuitApp(n string) (platform.AgentHit, error) {
	f.act("quit:" + n)
	return platform.AgentHit{App: n, Quit: true}, f.err
}

// greyJPEG is a 160 × 100 picture of one shade.
func greyJPEG(shade uint8) []byte {
	img := image.NewGray(image.Rect(0, 0, 160, 100))
	for i := range img.Pix {
		img.Pix[i] = shade
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	return b.Bytes()
}

func noSleep(t *testing.T) {
	old := agentSleep
	agentSleep = func(time.Duration) {}
	t.Cleanup(func() { agentSleep = old })
}

func TestRunAgentTool(t *testing.T) {
	noSleep(t)
	f := &fakeAgentScreen{on: true, effect: true, hit: platform.AgentHit{App: "Safari", Via: "AXPress", Element: "AXLink “Learn more”"}}
	call := func(tool, args string) (agentmcp.CallResult, string) {
		return runAgentTool(f, agentmcp.CallRequest{Tool: tool, Args: json.RawMessage(args)})
	}
	if r, act := call("screenshot", ""); r.Error != "" || len(r.JPEG) == 0 || act != "截图" {
		t.Fatalf("screenshot: %+v %q", r, act)
	}
	r, act := call("click", `{"x":10,"y":20,"double":true}`)
	if r.Error != "" || act != "双击 (10, 20)" || !strings.Contains(r.Text, "辅助功能 AXPress") ||
		!strings.Contains(r.Text, "Learn more") || !strings.Contains(r.Text, "有变化") {
		t.Fatalf("click: %+v %q", r, act)
	}
	if r, _ := call("key", `{"key":"l","modifiers":["cmd"]}`); !strings.Contains(r.Text, "按 cmd+l") {
		t.Fatalf("key: %+v", r)
	}
	if r, _ := call("scroll", `{"x":1,"y":1}`); r.Error == "" {
		t.Fatal("scroll by nothing should fail")
	}
	if r, _ := call("open_app", `{"name":"Safari"}`); r.Error != "" || !strings.Contains(r.Text, "短暂切到了前台") {
		t.Fatalf("open_app: %+v", r)
	}
	f.reuse = true
	if r, _ := call("open_app", `{"name":"Safari"}`); !strings.Contains(r.Text, "没有再开新窗口") {
		t.Fatalf("reused open_app: %+v", r)
	}
	if r, _ := call("list_windows", ``); !strings.Contains(r.Text, "window_id=42") {
		t.Fatalf("list_windows: %+v", r)
	}
	if r, _ := call("close_window", `{"window_id":42}`); r.Text != "已关闭 Safari「首页」" {
		t.Fatalf("close_window: %+v", r)
	}
	if r, _ := call("close_window", `{}`); r.Error == "" {
		t.Fatal("close_window without a window should fail")
	}
	if r, _ := call("quit_app", `{"name":"Safari"}`); r.Text != "已退出 Safari" {
		t.Fatalf("quit_app: %+v", r)
	}
	if r, _ := call("click", `{"x":"no"}`); r.Error == "" {
		t.Fatal("bad args should fail")
	}
	if r, _ := call("rm", `{}`); r.Error == "" {
		t.Fatal("an unknown tool should fail")
	}
	f.err = errors.New("这个位置没有窗口")
	if r, act := call("click", `{"x":1,"y":1}`); r.Error != "这个位置没有窗口" || act != "" {
		t.Fatalf("failed click: %+v %q", r, act)
	}
}

// A click that changes nothing is said to be unconfirmed, never just done; one that went to the
// process gets the borrow hint, and borrow reaches the platform.
func TestAgentToolSaysWhenNothingHappened(t *testing.T) {
	noSleep(t)
	f := &fakeAgentScreen{on: true, hit: platform.AgentHit{App: "Google Chrome", Via: "postToPid"}}
	r, _ := runAgentTool(f, agentmcp.CallRequest{Tool: "click", Args: json.RawMessage(`{"x":5,"y":5}`)})
	if !strings.Contains(r.Text, "未确认生效") || !strings.Contains(r.Text, "borrow: true") {
		t.Fatalf("no-effect click: %q", r.Text)
	}
	runAgentTool(f, agentmcp.CallRequest{Tool: "click", Args: json.RawMessage(`{"x":5,"y":5,"borrow":true}`)})
	if got := f.calls[len(f.calls)-1]; got != "click borrow=true" {
		t.Fatalf("borrow not passed on: %s", got)
	}
	// An AX action that says it failed but changed the screen did happen.
	no0 := false
	f.effect = true
	f.hit = platform.AgentHit{App: "Finder", Via: "AXOpen", Done: &no0}
	if r, _ := runAgentTool(f, agentmcp.CallRequest{Tool: "click", Args: json.RawMessage(`{"x":5,"y":5}`)}); !strings.Contains(r.Text, "有变化") {
		t.Fatalf("AX error but screen changed: %q", r.Text)
	}
	f.hit = platform.AgentHit{App: "Finder", Via: "AXMenu", Element: "菜单项 “Close Window”"}
	if r, _ := runAgentTool(f, agentmcp.CallRequest{Tool: "key", Args: json.RawMessage(`{"key":"w","modifiers":["cmd"]}`)}); !strings.Contains(r.Text, "菜单项") || !strings.Contains(r.Text, "Close Window") {
		t.Fatalf("menu shortcut: %q", r.Text)
	}
	f.hit = platform.AgentHit{App: "Google Chrome", Via: "deferred", Element: "AXTextField “Address”"}
	if r, _ := runAgentTool(f, agentmcp.CallRequest{Tool: "click", Args: json.RawMessage(`{"x":5,"y":5}`)}); !strings.Contains(r.Text, "接下来 type") {
		t.Fatalf("deferred click: %q", r.Text)
	}
	f.effect = false
	yes := true
	f.hit = platform.AgentHit{App: "Safari", Via: "AXFocused+postToPid", Confirmed: &yes}
	if r, _ := runAgentTool(f, agentmcp.CallRequest{Tool: "click", Args: json.RawMessage(`{"x":5,"y":5}`)}); !strings.Contains(r.Text, "焦点在这个元素上") {
		t.Fatalf("focused text box: %q", r.Text)
	}
	no := false
	f.hit = platform.AgentHit{App: "Finder", Via: "AXPress", Done: &no}
	if r, _ := runAgentTool(f, agentmcp.CallRequest{Tool: "click", Args: json.RawMessage(`{"x":5,"y":5}`)}); !strings.Contains(r.Text, "被 App 拒绝") {
		t.Fatalf("refused AX action: %q", r.Text)
	}
	f.hit = platform.AgentHit{App: "Safari", Via: "AXSelectedText", Confirmed: &yes}
	if r, _ := runAgentTool(f, agentmcp.CallRequest{Tool: "type", Args: json.RawMessage(`{"text":"hi"}`)}); !strings.Contains(r.Text, "确认写入") {
		t.Fatalf("confirmed typing: %q", r.Text)
	}
	f.hit = platform.AgentHit{App: "Google Chrome", Via: "borrowFocus"}
	if r, _ := runAgentTool(f, agentmcp.CallRequest{Tool: "key", Args: json.RawMessage(`{"key":"return"}`)}); !strings.Contains(r.Text, "借用前台") {
		t.Fatalf("borrowed key: %q", r.Text)
	}
}

func TestAgentWaitUntilStable(t *testing.T) {
	noSleep(t)
	f := &fakeAgentScreen{on: true}
	r, _ := runAgentTool(f, agentmcp.CallRequest{Tool: "wait", Args: json.RawMessage(`{"seconds":5,"until_stable":true}`)})
	if len(r.JPEG) == 0 || !strings.Contains(r.Text, "画面已稳定") {
		t.Fatalf("stable wait: %+v", r)
	}
	if r, _ := runAgentTool(f, agentmcp.CallRequest{Tool: "wait", Args: json.RawMessage(`{"seconds":99}`)}); r.Text != "已等 30.0 秒" {
		t.Fatalf("plain wait is capped: %q", r.Text)
	}
}

func TestScreenDiff(t *testing.T) {
	a := greyJPEG(100)
	if n, err := screenDiff(a, greyJPEG(100)); err != nil || n != 0 {
		t.Fatalf("same picture: %d %v", n, err)
	}
	if n, _ := screenDiff(a, greyJPEG(102)); n != 0 {
		t.Fatalf("JPEG-noise-sized change counted: %d", n)
	}
	if n, _ := screenDiff(a, greyJPEG(160)); n < 50 {
		t.Fatalf("whole-screen change: %d blocks", n)
	}
	// A change only in the menu bar strip (clock) doesn't count.
	img := image.NewGray(image.Rect(0, 0, 160, 100))
	for i := range img.Pix {
		img.Pix[i] = 100
	}
	for x := 0; x < 160; x++ {
		for y := 0; y < 3; y++ {
			img.Pix[y*160+x] = 250
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	if n, _ := screenDiff(a, b.Bytes()); n != 0 {
		t.Fatalf("menu bar change counted: %d", n)
	}
	if _, err := screenDiff(a, []byte("not a jpeg")); err == nil {
		t.Fatal("a bad picture should be an error")
	}
}

func TestOutcomeWording(t *testing.T) {
	h := platform.AgentHit{Via: "postToPid"}
	if got := outcome(h, 5, true); !strings.Contains(got, "只有一点变化") {
		t.Fatalf("small change: %q", got)
	}
	if got := outcome(h, 300, true); !strings.Contains(got, "看起来生效了") {
		t.Fatalf("big change: %q", got)
	}
	if got := outcome(h, 0, false); !strings.Contains(got, "未确认生效") {
		t.Fatalf("no screenshots: %q", got)
	}
	if got := viaText("AXFocused+borrowCursor"); got != "辅助功能 AXFocused + 借用光标（真光标移过去点完已放回）" {
		t.Fatalf("viaText: %q", got)
	}
}

// lateScreen changes only from its third picture on: an effect that shows late (a page loading).
type lateScreen struct {
	fakeAgentScreen
	shots int
}

func (l *lateScreen) AgentScreenshot(int) ([]byte, int, int, error) {
	l.shots++
	if l.shots >= 3 {
		return greyJPEG(200), 160, 100, nil
	}
	return greyJPEG(50), 160, 100, nil
}

func TestAgentObserveLooksAgainLater(t *testing.T) {
	noSleep(t)
	l := &lateScreen{fakeAgentScreen: fakeAgentScreen{on: true, hit: platform.AgentHit{App: "Google Chrome", Via: "borrowCursor"}}}
	r, _ := runAgentTool(l, agentmcp.CallRequest{Tool: "click", Args: json.RawMessage(`{"x":5,"y":5}`)})
	if !strings.Contains(r.Text, "看起来生效了") || l.shots != 3 {
		t.Fatalf("late effect: %q after %d shots", r.Text, l.shots)
	}
}
