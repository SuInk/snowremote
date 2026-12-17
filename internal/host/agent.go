package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"anyremote/internal/agentmcp"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// agentIdleAfter is how long after its last tool call the agent counts as done (AIIdle).
const agentIdleAfter = 8 * time.Second

// agentState is the agent screen's side of the Server: the pause, and what the agent did last.
type agentState struct {
	gate agentGate

	mu         sync.Mutex
	inFlight   int
	lastAction string
	lastAt     time.Time
}

// agentScreen is the platform's agent screen, nil when it has none.
func (s *Server) agentScreen() platform.AgentScreen {
	a, _ := s.plat.(platform.AgentScreen)
	return a
}

// AgentState is the agent screen as the phone sees it.
func (s *Server) AgentState() protocol.AgentState {
	st := protocol.AgentState{Paused: s.agent.gate.Paused(), Waiting: s.agent.gate.Waiting()}
	a := s.agentScreen()
	if a == nil {
		return st
	}
	st.Available = true
	st.DisplayID = a.AgentScreenID()
	st.On = st.DisplayID != 0
	s.agent.mu.Lock()
	st.LastAction = s.agent.lastAction
	if !s.agent.lastAt.IsZero() {
		st.LastAt = s.agent.lastAt.UnixMilli()
	}
	st.Status = agentStatus(s.agent.inFlight, s.agent.lastAt, time.Now(), st.Paused)
	s.agent.mu.Unlock()
	return st
}

// agentStatus is what the agent is doing: working while a call runs or was made lately.
func agentStatus(inFlight int, lastAt, now time.Time, paused bool) protocol.AIStatus {
	switch {
	case lastAt.IsZero() && inFlight == 0:
		return ""
	case inFlight > 0 && !paused, now.Sub(lastAt) < agentIdleAfter:
		return protocol.AIWorking
	}
	return protocol.AIIdle
}

// AgentControl turns the agent screen on or off, or pauses or resumes the agent.
func (s *Server) AgentControl(action string) error {
	switch action {
	case protocol.AgentPause:
		s.agent.gate.SetPaused(true)
	case protocol.AgentResume:
		s.agent.gate.SetPaused(false)
	case protocol.AgentStart, protocol.AgentStop:
		a := s.agentScreen()
		if a == nil {
			return errors.New("这台电脑不能开代理屏")
		}
		if action == protocol.AgentStart {
			if _, err := a.StartAgentScreen(platform.AgentScreenWidth, platform.AgentScreenHeight); err != nil {
				return err
			}
		} else {
			a.StopAgentScreen()
		}
		// The screens changed: everyone's list of displays too.
		go s.broadcastEnvelope(protocol.MsgStateSnapshot, s.Snapshot())
	default:
		return fmt.Errorf("unknown agent action %q", action)
	}
	s.agentChanged()
	return nil
}

// agentChanged tells every phone and the Mac's own window what the agent screen is now.
func (s *Server) agentChanged() {
	st := s.AgentState()
	s.broadcastEnvelope(protocol.MsgAgentState, st)
	s.agentWatchMu.Lock()
	fn := s.agentWatch
	s.agentWatchMu.Unlock()
	if fn != nil {
		fn(st)
	}
}

// OnAgentState has fn called with the agent screen's state whenever it changes (the Mac app's
// switches). nil stops it.
func (s *Server) OnAgentState(fn func(protocol.AgentState)) {
	s.agentWatchMu.Lock()
	s.agentWatch = fn
	s.agentWatchMu.Unlock()
}

// AgentCall runs one of the agent's tool calls on the agent screen, after any pause, turning the
// screen on first if it is off.
func (s *Server) AgentCall(ctx context.Context, req agentmcp.CallRequest) agentmcp.CallResult {
	a := s.agentScreen()
	if a == nil {
		return agentmcp.CallResult{Error: "这台电脑不能开代理屏"}
	}
	s.agent.mu.Lock()
	s.agent.inFlight++
	s.agent.mu.Unlock()
	defer func() {
		s.agent.mu.Lock()
		s.agent.inFlight--
		s.agent.mu.Unlock()
	}()
	if err := s.agent.gate.Wait(ctx, s.agentChanged); err != nil {
		return agentmcp.CallResult{Error: "已暂停，调用被取消"}
	}
	if a.AgentScreenID() == 0 {
		if _, err := a.StartAgentScreen(platform.AgentScreenWidth, platform.AgentScreenHeight); err != nil {
			return agentmcp.CallResult{Error: err.Error()}
		}
		go s.broadcastEnvelope(protocol.MsgStateSnapshot, s.Snapshot())
	}
	res, action := runAgentTool(a, req)
	if action != "" {
		s.agent.mu.Lock()
		s.agent.lastAction = action
		s.agent.lastAt = time.Now()
		s.agent.mu.Unlock()
	}
	s.agentChanged()
	return res
}

// agentArgs are every tool's arguments; each tool reads its own.
type agentArgs struct {
	X           float64  `json:"x"`
	Y           float64  `json:"y"`
	Button      string   `json:"button"`
	Double      bool     `json:"double"`
	Borrow      bool     `json:"borrow"`
	DX          int      `json:"dx"`
	DY          int      `json:"dy"`
	Text        string   `json:"text"`
	Key         string   `json:"key"`
	Modifiers   []string `json:"modifiers"`
	Name        string   `json:"name"`
	WindowID    uint32   `json:"window_id"`
	Seconds     float64  `json:"seconds"`
	UntilStable bool     `json:"until_stable"`
}

// Seeing whether an action changed the screen: a small screenshot before and one a moment after.
const (
	agentCheckWidth  = 480
	agentCheckSettle = 600 * time.Millisecond
)

// agentSleep is time.Sleep, swapped out in tests.
var agentSleep = time.Sleep

// agentObserve runs act between two small screenshots of the agent screen: how many parts of it
// changed, and whether that could be told at all.
func agentObserve(a platform.AgentScreen, act func() error) (changed int, known bool, err error) {
	before, _, _, berr := a.AgentScreenshot(agentCheckWidth)
	if err := act(); err != nil {
		return 0, false, err
	}
	if berr != nil {
		return 0, false, nil
	}
	agentSleep(agentCheckSettle)
	after, _, _, aerr := a.AgentScreenshot(agentCheckWidth)
	if aerr != nil {
		return 0, false, nil
	}
	n, derr := screenDiff(before, after)
	if derr == nil && n < agentSmallChange {
		// A page that loads, a window that animates: one more look a little later.
		agentSleep(agentCheckLate)
		if later, _, _, lerr := a.AgentScreenshot(agentCheckWidth); lerr == nil {
			if m, err := screenDiff(before, later); err == nil && m > n {
				n = m
			}
		}
	}
	return n, derr == nil, nil
}

// viaText says in words how an action was done.
func viaText(via string) string {
	parts := strings.Split(via, "+")
	for i, p := range parts {
		switch p {
		case "postToPid":
			parts[i] = "postToPid（只发给这个 App 的进程）"
		case "borrowCursor":
			parts[i] = "借用光标（真光标移过去点完已放回）"
		case "borrowFocus":
			parts[i] = "借用前台（App 短暂切到前台，按完已切回）"
		case "AXSelectedText":
			parts[i] = "辅助功能写入文字"
		case "AXCloseButton":
			parts[i] = "辅助功能按下窗口的关闭按钮"
		case "AXMenu":
			parts[i] = "辅助功能按下 App 菜单里对应的菜单项"
		default:
			parts[i] = "辅助功能 " + p
		}
	}
	return strings.Join(parts, " + ")
}

const agentBorrowHint = "这个 App 在后台可能不认这种操作，可以加 borrow: true 重试（会短暂借用光标或前台）。"

// agentCheckLate: the second look when the first saw little.
const agentCheckLate = 1200 * time.Millisecond

// agentSmallChange: fewer changed blocks than this may be no more than a focus ring or caret.
const agentSmallChange = 20

// outcome tells the agent whether the action showed: what the screen did, and what to try if
// nothing did.
func outcome(h platform.AgentHit, changed int, known bool) string {
	if known && changed >= agentSmallChange {
		return fmt.Sprintf("代理屏画面有变化（%d 处），看起来生效了。", changed)
	}
	if known && changed > 0 {
		return fmt.Sprintf("代理屏画面只有一点变化（%d 处，可能只是焦点框或光标），不一定生效，截图确认。", changed)
	}
	if h.Done != nil && !*h.Done {
		return "辅助功能动作被 App 拒绝，画面也没变：未生效。"
	}
	if !known {
		return "未确认生效（截不到图来比较）。"
	}
	if h.Confirmed != nil && *h.Confirmed {
		return "画面没变，但已读回：焦点在这个元素上。"
	}
	msg := "代理屏画面没有变化：未确认生效。"
	if strings.Contains(h.Via, "postToPid") {
		msg += agentBorrowHint
	}
	return msg
}

// runAgentTool does one tool call on the agent screen; action describes it for the phone.
func runAgentTool(a platform.AgentScreen, req agentmcp.CallRequest) (agentmcp.CallResult, string) {
	var args agentArgs
	if len(req.Args) > 0 {
		if err := json.Unmarshal(req.Args, &args); err != nil {
			return agentmcp.CallResult{Error: "参数不对：" + err.Error()}, ""
		}
	}
	fail := func(err error) (agentmcp.CallResult, string) { return agentmcp.CallResult{Error: err.Error()}, "" }
	where := func(h platform.AgentHit) string {
		s := ""
		if h.App != "" {
			s = h.App + " 的窗口，"
		}
		s += "方式：" + viaText(h.Via)
		if h.Element != "" {
			s += "，元素：" + h.Element
		}
		return s
	}

	switch req.Tool {
	case "screenshot":
		jpeg, w, h, err := a.AgentScreenshot(0)
		if err != nil {
			return fail(err)
		}
		return agentmcp.CallResult{JPEG: jpeg, Text: fmt.Sprintf("代理屏截图 %d×%d，坐标单位是点，左上角是 (0,0)。顶部菜单栏显示的是 macOS 当前的活动 App，不一定是代理屏上的 App。", w, h)}, "截图"

	case "wait":
		secs := args.Seconds
		if secs <= 0 {
			secs = 1
		}
		secs = min(secs, 30)
		if !args.UntilStable {
			agentSleep(time.Duration(secs * float64(time.Second)))
			return agentmcp.CallResult{Text: fmt.Sprintf("已等 %.1f 秒", secs)}, ""
		}
		prev, _, _, err := a.AgentScreenshot(agentCheckWidth)
		if err != nil {
			return fail(err)
		}
		waited, stable := 0.0, false
		for waited < secs {
			agentSleep(500 * time.Millisecond)
			waited += 0.5
			cur, _, _, err := a.AgentScreenshot(agentCheckWidth)
			if err != nil {
				return fail(err)
			}
			if n, err := screenDiff(prev, cur); err == nil && n == 0 {
				stable = true
				break
			}
			prev = cur
		}
		jpeg, _, _, err := a.AgentScreenshot(0)
		if err != nil {
			return fail(err)
		}
		if stable {
			return agentmcp.CallResult{JPEG: jpeg, Text: fmt.Sprintf("画面已稳定（等了 %.1f 秒）", waited)}, ""
		}
		return agentmcp.CallResult{JPEG: jpeg, Text: fmt.Sprintf("等了 %.1f 秒，画面还在变化", waited)}, ""

	case "click":
		button, clicks := 0, 1
		if args.Button == "right" {
			button = 1
		}
		if args.Double {
			clicks = 2
		}
		var h platform.AgentHit
		changed, known, err := agentObserve(a, func() (err error) {
			h, err = a.AgentClick(args.X, args.Y, button, clicks, args.Borrow)
			return err
		})
		if err != nil {
			return fail(err)
		}
		verb := fmt.Sprintf("点击 (%.0f, %.0f)", args.X, args.Y)
		if clicks == 2 {
			verb = fmt.Sprintf("双击 (%.0f, %.0f)", args.X, args.Y)
		} else if button == 1 {
			verb = fmt.Sprintf("右键 (%.0f, %.0f)", args.X, args.Y)
		}
		if h.Via == "deferred" {
			return agentmcp.CallResult{Text: fmt.Sprintf("%s：%s 的输入框 %s 记下了。这个 App 在后台不认点击，接下来 type 会让它短暂切到前台，真点一下这个框再输入。", verb, h.App, h.Element)}, verb
		}
		return agentmcp.CallResult{Text: fmt.Sprintf("%s：%s。%s", verb, where(h), outcome(h, changed, known))}, verb

	case "scroll":
		if args.DX == 0 && args.DY == 0 {
			return fail(errors.New("dx 和 dy 不能都是 0"))
		}
		var h platform.AgentHit
		changed, known, err := agentObserve(a, func() (err error) {
			h, err = a.AgentScroll(args.X, args.Y, args.DX, args.DY)
			return err
		})
		if err != nil {
			return fail(err)
		}
		said := strings.Replace(outcome(h, changed, known), agentBorrowHint, "", 1)
		return agentmcp.CallResult{Text: fmt.Sprintf("滚动：%s。%s", where(h), said)}, fmt.Sprintf("滚动 (%.0f, %.0f)", args.X, args.Y)

	case "type":
		if args.Text == "" {
			return fail(errors.New("text 是空的"))
		}
		var h platform.AgentHit
		changed, known, err := agentObserve(a, func() (err error) {
			h, err = a.AgentType(args.Text)
			return err
		})
		if err != nil {
			return fail(err)
		}
		n := len([]rune(args.Text))
		if h.Confirmed != nil && *h.Confirmed {
			return agentmcp.CallResult{Text: fmt.Sprintf("输入 %d 个字：%s。已读回文字框，确认写入。", n, where(h))}, "输入文字"
		}
		return agentmcp.CallResult{Text: fmt.Sprintf("输入 %d 个字：%s。%s", n, where(h), outcome(h, changed, known))}, "输入文字"

	case "key":
		if args.Key == "" {
			return fail(errors.New("key 是空的"))
		}
		var h platform.AgentHit
		changed, known, err := agentObserve(a, func() (err error) {
			h, err = a.AgentKey(args.Key, args.Modifiers, args.Borrow)
			return err
		})
		if err != nil {
			return fail(err)
		}
		combo := strings.Join(append(append([]string{}, args.Modifiers...), args.Key), "+")
		return agentmcp.CallResult{Text: fmt.Sprintf("按 %s：%s。%s", combo, where(h), outcome(h, changed, known))}, "按键 " + combo

	case "open_app":
		if strings.TrimSpace(args.Name) == "" {
			return fail(errors.New("name 是空的"))
		}
		h, err := a.AgentOpenApp(args.Name)
		if err != nil {
			return fail(err)
		}
		text := fmt.Sprintf("已打开 %s，%d 个窗口移到了代理屏（window_id %d）。", h.App, h.Moved, h.WindowID)
		if h.Reused {
			text = fmt.Sprintf("%s 已经有窗口在代理屏上（window_id %d），没有再开新窗口，只是把它放到前面。", h.App, h.WindowID)
		}
		switch {
		case h.OnTop && h.BorrowedFocus:
			text += "为了把它放到代理屏最前，App 短暂切到了前台，已切回。"
		case h.OnTop:
			text += "它在代理屏最前。"
		default:
			text += "它可能被代理屏上别的窗口挡住了一部分，先截图看看。"
		}
		return agentmcp.CallResult{Text: text}, "打开 " + h.App

	case "list_windows":
		list, err := a.AgentWindows()
		if err != nil {
			return fail(err)
		}
		if len(list) == 0 {
			return agentmcp.CallResult{Text: "代理屏上没有窗口"}, ""
		}
		var b strings.Builder
		b.WriteString("代理屏上的窗口，从前到后：\n")
		for _, w := range list {
			fmt.Fprintf(&b, "- window_id=%d %s「%s」 x=%d y=%d 宽=%d 高=%d\n", w.WindowID, w.App, w.Title, w.X, w.Y, w.Width, w.Height)
		}
		return agentmcp.CallResult{Text: b.String()}, ""

	case "close_window":
		if args.WindowID == 0 {
			return fail(errors.New("要 window_id（list_windows 里有）"))
		}
		h, err := a.AgentCloseWindow(args.WindowID)
		if err != nil {
			return fail(err)
		}
		if !h.Closed {
			return agentmcp.CallResult{Text: fmt.Sprintf("按了 %s「%s」的关闭按钮，但窗口还在（可能在问要不要保存），截图看看。", h.App, h.Title)}, "关窗口"
		}
		return agentmcp.CallResult{Text: fmt.Sprintf("已关闭 %s「%s」", h.App, h.Title)}, "关窗口"

	case "quit_app":
		if strings.TrimSpace(args.Name) == "" {
			return fail(errors.New("name 是空的"))
		}
		h, err := a.AgentQuitApp(args.Name)
		if err != nil {
			return fail(err)
		}
		if !h.Quit {
			return agentmcp.CallResult{Text: fmt.Sprintf("已让 %s 退出，但它还没退（可能在问要不要保存），截图看看。", h.App)}, "退出 " + h.App
		}
		return agentmcp.CallResult{Text: fmt.Sprintf("已退出 %s", h.App)}, "退出 " + h.App
	}
	return fail(fmt.Errorf("没有这个工具：%s", req.Tool))
}

// serveAgentSocket listens for the MCP server (agentmcp) on its local socket until ctx ends.
// Only this user can open it: the socket is 0600 in a 0700 folder.
func (s *Server) serveAgentSocket(ctx context.Context) {
	if s.agentScreen() == nil {
		return
	}
	path := agentmcp.SocketPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		log.Printf("agent socket: %v", err)
		return
	}
	// A socket left by a host that has gone: take its place. One that answers belongs to a host
	// still running, which keeps it.
	if c, err := net.DialTimeout("unix", path, 300*time.Millisecond); err == nil {
		c.Close()
		log.Printf("agent socket: %s is in use by another AnyRemote", path)
		return
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		log.Printf("agent socket: %v", err)
		return
	}
	_ = os.Chmod(path, 0o600)
	mux := http.NewServeMux()
	mux.HandleFunc(agentmcp.CallPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req agentmcp.CallRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res := s.AgentCall(r.Context(), req)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(res)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		_ = srv.Close()
		_ = os.Remove(path)
	}()
	go func() {
		// The agent goes idle a while after its last call: tell the phones.
		tk := time.NewTicker(2 * time.Second)
		defer tk.Stop()
		last := s.AgentState().Status
		for {
			select {
			case <-ctx.Done():
				return
			case <-tk.C:
				if st := s.AgentState().Status; st != last {
					last = st
					s.agentChanged()
				}
			}
		}
	}()
	_ = srv.Serve(ln)
}
