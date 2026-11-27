package agenthub

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"anyremote/internal/catalog"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

type Options struct {
	AntigravityBrainDir string
	ClaudeProjectsDir   string
	CodexSessionsDir    string
	DefaultWorkspace    string
}

type threadRecord struct {
	summary  protocol.AgentThreadSummary
	filePath string
	rawID    string
	mtimeNs  int64
	fileSize int64
}

type overlayTurn struct {
	baseSize int64
	messages []protocol.AgentMessage
}

// Hub discovers and streams structured conversations from Antigravity, Claude, and Codex,
// dispatches remote prompts, and provides native Git diff inspection & file-level approval/rollback.
type Hub struct {
	opts    Options
	catalog *catalog.Registry
	plat    platform.Provider

	mu       sync.Mutex
	gitMu    sync.Mutex
	records  map[string]threadRecord
	overlays map[string]*overlayTurn
	gitCache map[string]cachedGitCount
}

type cachedGitCount struct {
	count int
	at    time.Time
}

func NewHub(opts Options, cat *catalog.Registry, plat platform.Provider) *Hub {
	home, _ := os.UserHomeDir()
	if opts.AntigravityBrainDir == "" && home != "" {
		opts.AntigravityBrainDir = filepath.Join(home, ".gemini", "antigravity", "brain")
	}
	if opts.ClaudeProjectsDir == "" && home != "" {
		opts.ClaudeProjectsDir = filepath.Join(home, ".claude", "projects")
	}
	if opts.CodexSessionsDir == "" && home != "" {
		opts.CodexSessionsDir = filepath.Join(home, ".codex", "sessions")
	}
	if opts.DefaultWorkspace == "" {
		if cwd, err := os.Getwd(); err == nil {
			opts.DefaultWorkspace = cwd
		}
	}
	return &Hub{
		opts:     opts,
		catalog:  cat,
		plat:     plat,
		records:  make(map[string]threadRecord),
		overlays: make(map[string]*overlayTurn),
		gitCache: make(map[string]cachedGitCount),
	}
}

func (h *Hub) ListThreads() []protocol.AgentThreadSummary {
	var list []threadRecord

	// 1. Antigravity conversations (~/.gemini/antigravity/brain/<id>/.system_generated/logs/transcript.jsonl)
	if h.opts.AntigravityBrainDir != "" {
		entries, _ := os.ReadDir(h.opts.AntigravityBrainDir)
		for _, ent := range entries {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			tf := filepath.Join(h.opts.AntigravityBrainDir, ent.Name(), ".system_generated", "logs", "transcript.jsonl")
			st, err := os.Stat(tf)
			if err != nil || st.Size() == 0 {
				continue
			}
			rec, ok := h.summarizeAntigravity(ent.Name(), tf, st)
			if ok {
				list = append(list, rec)
			}
		}
	}

	// 2. Claude sessions (~/.claude/projects/<slug>/<id>.jsonl)
	if h.opts.ClaudeProjectsDir != "" {
		projDirs, _ := os.ReadDir(h.opts.ClaudeProjectsDir)
		for _, pd := range projDirs {
			if !pd.IsDir() || strings.HasPrefix(pd.Name(), ".") {
				continue
			}
			subDir := filepath.Join(h.opts.ClaudeProjectsDir, pd.Name())
			files, _ := os.ReadDir(subDir)
			for _, f := range files {
				if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
					continue
				}
				fp := filepath.Join(subDir, f.Name())
				st, err := os.Stat(fp)
				if err != nil || st.Size() == 0 {
					continue
				}
				rawID := strings.TrimSuffix(f.Name(), ".jsonl")
				if rec, ok := h.summarizeClaude(rawID, fp, st); ok {
					list = append(list, rec)
				}
			}
		}
	}

	// 3. Codex sessions (~/.codex/sessions/**/*.jsonl)
	if h.opts.CodexSessionsDir != "" {
		_ = filepath.WalkDir(h.opts.CodexSessionsDir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
				return nil
			}
			st, err := os.Stat(path)
			if err != nil || st.Size() == 0 {
				return nil
			}
			rawID := strings.TrimSuffix(d.Name(), ".jsonl")
			if rec, ok := h.summarizeCodex(rawID, path, st); ok {
				list = append(list, rec)
			}
			return nil
		})
	}

	sort.Slice(list, func(i, j int) bool {
		return list[i].summary.UpdatedAt > list[j].summary.UpdatedAt
	})
	if len(list) > 40 {
		list = list[:40]
	}

	h.mu.Lock()
	for _, r := range list {
		h.records[r.summary.ThreadID] = r
	}
	h.mu.Unlock()

	out := make([]protocol.AgentThreadSummary, 0, len(list))
	for _, r := range list {
		s := r.summary
		if s.Workspace != "" {
			s.ChangedFiles = h.cachedChangedFileCount(s.Workspace)
		}
		out = append(out, s)
	}
	return out
}

func (h *Hub) ThreadFileState(threadID string) (int64, int64, int, bool) {
	h.mu.Lock()
	rec, ok := h.records[threadID]
	ovLen := 0
	if ov := h.overlays[threadID]; ov != nil {
		ovLen = len(ov.messages)
	}
	h.mu.Unlock()
	if !ok {
		_ = h.ListThreads()
		h.mu.Lock()
		rec, ok = h.records[threadID]
		h.mu.Unlock()
		if !ok {
			return 0, 0, 0, false
		}
	}
	st, err := os.Stat(rec.filePath)
	if err != nil {
		return 0, 0, ovLen, false
	}
	return st.ModTime().UnixNano(), st.Size(), ovLen, true
}

func (h *Hub) ReadThread(threadID string) (protocol.AgentThreadSnapshotPayload, error) {
	h.mu.Lock()
	rec, ok := h.records[threadID]
	h.mu.Unlock()
	if !ok {
		_ = h.ListThreads()
		h.mu.Lock()
		rec, ok = h.records[threadID]
		h.mu.Unlock()
		if !ok {
			return protocol.AgentThreadSnapshotPayload{}, fmt.Errorf("thread %q not found", threadID)
		}
	}

	st, err := os.Stat(rec.filePath)
	if err != nil {
		return protocol.AgentThreadSnapshotPayload{}, err
	}

	var msgs []protocol.AgentMessage
	var updatedSummary protocol.AgentThreadSummary
	switch rec.summary.Provider {
	case protocol.ProviderAntigravity:
		updatedSummary, msgs = h.parseAntigravityFull(rec.rawID, rec.filePath, st)
	case protocol.ProviderClaude:
		updatedSummary, msgs = h.parseClaudeFull(rec.rawID, rec.filePath, st)
	case protocol.ProviderCodex:
		updatedSummary, msgs = h.parseCodexFull(rec.rawID, rec.filePath, st)
	default:
		return protocol.AgentThreadSnapshotPayload{}, errors.New("unsupported provider")
	}

	if updatedSummary.Workspace != "" {
		updatedSummary.ChangedFiles = h.cachedChangedFileCount(updatedSummary.Workspace)
	}

	// Merge any pending/overlay messages if underlying transcript hasn't absorbed them yet
	h.mu.Lock()
	h.records[threadID] = threadRecord{
		summary:  updatedSummary,
		filePath: rec.filePath,
		rawID:    rec.rawID,
		mtimeNs:  st.ModTime().UnixNano(),
		fileSize: st.Size(),
	}
	if ov := h.overlays[threadID]; ov != nil {
		if st.Size() > ov.baseSize+64 {
			// Real transcript grew with new turn; clear optimistic user prompt (keep shell replies if any)
			var keep []protocol.AgentMessage
			for _, m := range ov.messages {
				if !m.Pending {
					keep = append(keep, m)
				}
			}
			if len(keep) == 0 {
				delete(h.overlays, threadID)
			} else {
				ov.messages = keep
				msgs = append(msgs, keep...)
			}
		} else {
			msgs = append(msgs, ov.messages...)
		}
	}
	h.mu.Unlock()

	if len(msgs) > 80 {
		msgs = msgs[len(msgs)-80:]
	}
	updatedSummary.MessageCount = len(msgs)
	return protocol.AgentThreadSnapshotPayload{
		Summary:  updatedSummary,
		Messages: msgs,
	}, nil
}

// SendPrompt dispatches a native mobile prompt to the target AI coding session or workspace shell.
func (h *Hub) SendPrompt(req protocol.SendAgentPromptRequest) (protocol.AgentPromptAckPayload, error) {
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return protocol.AgentPromptAckPayload{}, errors.New("prompt cannot be empty")
	}

	h.mu.Lock()
	rec, hasRec := h.records[req.ThreadID]
	h.mu.Unlock()

	provider := req.Provider
	workspace := req.Workspace
	rawID := ""
	var baseSize int64
	if hasRec {
		if provider == "" {
			provider = rec.summary.Provider
		}
		if workspace == "" {
			workspace = rec.summary.Workspace
		}
		rawID = rec.rawID
		if st, err := os.Stat(rec.filePath); err == nil {
			baseSize = st.Size()
		}
	}
	if workspace == "" {
		workspace = h.opts.DefaultWorkspace
	}

	// 1. Direct Workspace Shell Command (`! <cmd>` or `$ <cmd>`)
	if strings.HasPrefix(prompt, "! ") || strings.HasPrefix(prompt, "$ ") || strings.HasPrefix(prompt, "!") && len(prompt) > 1 {
		cmdStr := strings.TrimSpace(strings.TrimLeft(prompt, "!$"))
		h.appendOverlay(req.ThreadID, baseSize, protocol.AgentMessage{
			ID:        fmt.Sprintf("usr-%d", time.Now().UnixNano()),
			Role:      "user",
			Text:      "$ " + cmdStr,
			Timestamp: time.Now().Unix(),
		})
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "/bin/sh", "-c", cmdStr)
			if workspace != "" {
				cmd.Dir = workspace
			}
			out, err := cmd.CombinedOutput()
			txt := strings.TrimSpace(string(out))
			if txt == "" && err == nil {
				txt = "(命令已成功执行，无标准输出)"
			} else if err != nil {
				txt = fmt.Sprintf("退出错误: %v\n%s", err, txt)
			}
			if len(txt) > 4000 {
				txt = txt[:4000] + "\n… (已截断)"
			}
			h.appendOverlay(req.ThreadID, baseSize, protocol.AgentMessage{
				ID:        fmt.Sprintf("sh-%d", time.Now().UnixNano()),
				Role:      "assistant",
				Text:      "```text\n" + txt + "\n```",
				ToolCalls: []protocol.AgentToolCall{{Name: "run_command", Summary: "$ " + truncateRunes(cmdStr, 36)}},
				Model:     "workspace-shell",
				Timestamp: time.Now().Unix(),
			})
		}()
		return protocol.AgentPromptAckPayload{
			ThreadID: req.ThreadID,
			Delivery: "shell",
			Note:     "已在工作区直接执行命令",
		}, nil
	}

	// Record optimistic pending user message immediately
	h.appendOverlay(req.ThreadID, baseSize, protocol.AgentMessage{
		ID:        fmt.Sprintf("pending-%d", time.Now().UnixNano()),
		Role:      "user",
		Text:      prompt,
		Timestamp: time.Now().Unix(),
		Pending:   true,
	})

	// 2. Headless CLI resume if `claude` or `codex` CLI binary is available
	if h.catalog != nil && (provider == protocol.ProviderClaude || provider == protocol.ProviderCodex) {
		cliBin := h.catalog.ResolveCLICommand(provider)
		if cliBin != "" {
			go h.execHeadlessAgentCLI(req.ThreadID, baseSize, provider, cliBin, rawID, workspace, prompt)
			return protocol.AgentPromptAckPayload{
				ThreadID: req.ThreadID,
				Delivery: "cli",
				Note:     fmt.Sprintf("已通过 %s CLI 提交指令", provider),
			}, nil
		}
	}

	// 3. Live Desktop App Injection (Antigravity.app / Claude.app / Codex.app) via Focus + IME Paste + Submit
	if h.plat != nil {
		if winID, appName, ok := h.findProviderWindow(provider, workspace); ok {
			go func() {
				_ = h.plat.FocusWindow(winID)
				time.Sleep(120 * time.Millisecond)
				_ = h.plat.InjectInput(protocol.InputEvent{
					WindowID: winID,
					Kind:     protocol.InputIMEText,
					Text:     prompt,
					Submit:   protocol.SubmitEnter,
				})
			}()
			return protocol.AgentPromptAckPayload{
				ThreadID: req.ThreadID,
				Delivery: "gui_inject",
				Note:     fmt.Sprintf("已投递至电脑端 %s 窗口，正在实时同步回复流", appName),
			}, nil
		}
	}

	return protocol.AgentPromptAckPayload{
		ThreadID: req.ThreadID,
		Delivery: "queued",
		Note:     "已记录指令（提示：在电脑打开对应应用窗口，或输入 `! 命令` 可直接在工作区运行脚本）",
	}, nil
}

func (h *Hub) execHeadlessAgentCLI(threadID string, baseSize int64, provider, cliBin, rawID, workspace, prompt string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	var args []string
	switch provider {
	case protocol.ProviderClaude:
		if rawID != "" {
			args = []string{"-p", "--resume", rawID, prompt}
		} else {
			args = []string{"-p", prompt}
		}
	case protocol.ProviderCodex:
		args = []string{"exec", prompt}
	default:
		return
	}

	cmd := exec.CommandContext(ctx, cliBin, args...)
	if workspace != "" {
		cmd.Dir = workspace
	}
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) > 0 {
		h.appendOverlay(threadID, baseSize, protocol.AgentMessage{
			ID:        fmt.Sprintf("cli-%d", time.Now().UnixNano()),
			Role:      "assistant",
			Text:      strings.TrimSpace(string(out)),
			Model:     provider + "-cli",
			Timestamp: time.Now().Unix(),
		})
	}
}

func (h *Hub) findProviderWindow(provider, workspace string) (uint32, string, bool) {
	wins, err := h.plat.ListWindows()
	if err != nil || len(wins) == 0 {
		return 0, "", false
	}
	wsBase := strings.ToLower(filepath.Base(workspace))
	var fallback *protocol.WindowInfo
	for i := range wins {
		w := &wins[i]
		if w.IsPopup || w.Minimized {
			continue
		}
		matchApp := false
		switch provider {
		case protocol.ProviderAntigravity:
			matchApp = w.AppID == "antigravity" || strings.Contains(strings.ToLower(w.BundleID), "antigravity") || strings.Contains(strings.ToLower(w.AppName), "antigravity")
		case protocol.ProviderClaude:
			matchApp = w.AppID == "claude" || strings.Contains(strings.ToLower(w.BundleID), "claude") || strings.Contains(strings.ToLower(w.AppName), "claude")
		case protocol.ProviderCodex:
			matchApp = w.AppID == "codex" || strings.Contains(strings.ToLower(w.BundleID), "codex") || strings.Contains(strings.ToLower(w.AppName), "codex")
		}
		if !matchApp {
			continue
		}
		if wsBase != "" && strings.Contains(strings.ToLower(w.Title), wsBase) {
			return w.WindowID, w.AppName, true
		}
		if fallback == nil || w.Focused {
			fallback = w
		}
	}
	if fallback != nil {
		return fallback.WindowID, fallback.AppName, true
	}
	return 0, "", false
}

func (h *Hub) appendOverlay(threadID string, baseSize int64, msg protocol.AgentMessage) {
	if threadID == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	ov := h.overlays[threadID]
	if ov == nil {
		ov = &overlayTurn{baseSize: baseSize}
		h.overlays[threadID] = ov
	}
	ov.messages = append(ov.messages, msg)
}

// MARK: - Parsers for Antigravity, Claude, and Codex JSONL

var (
	reUserReqTag   = regexp.MustCompile(`(?s)<USER_REQUEST>\s*(.*?)\s*</USER_REQUEST>`)
	reRelayNoteTag = regexp.MustCompile(`(?s)<note>\s*(.*?)\s*</note>`)
	reCwdTag       = regexp.MustCompile(`(?s)<cwd>\s*(.*?)\s*</cwd>`)
	reWorkspaceLn  = regexp.MustCompile(`Active Workspaces:\s*\n-\s*([^\n\r]+)`)
)

func cleanPromptText(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "<CONTEXT_SUMMARY>") {
		return ""
	}
	if m := reUserReqTag.FindStringSubmatch(s); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	if m := reRelayNoteTag.FindStringSubmatch(s); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	if strings.HasPrefix(s, "<environment_context>") || strings.HasPrefix(s, "<permissions instructions>") || strings.HasPrefix(s, "# AGENTS.md") {
		return ""
	}
	// Strip trailing <ADDITIONAL_METADATA> or <SYSTEM_MESSAGE> blocks if present
	if idx := strings.Index(s, "<ADDITIONAL_METADATA>"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	if idx := strings.Index(s, "<SYSTEM_MESSAGE>"); idx >= 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

func summarizeToolCall(name string, args map[string]any) protocol.AgentToolCall {
	short := name
	switch name {
	case "edit_file", "Edit", "MultiEdit", "apply_patch":
		if p, ok := strArg(args, "Path", "file_path", "path"); ok {
			short = "编辑 " + filepath.Base(p)
		} else {
			short = "编辑代码文件"
		}
	case "write_file", "Write":
		if p, ok := strArg(args, "Path", "file_path", "path"); ok {
			short = "新建 " + filepath.Base(p)
		} else {
			short = "写入文件"
		}
	case "read_file", "Read":
		if p, ok := strArg(args, "Path", "file_path", "path"); ok {
			short = "读取 " + filepath.Base(p)
		} else {
			short = "读取文件"
		}
	case "run_command", "Bash", "exec", "shell":
		if ts, ok := strArg(args, "toolSummary", "description"); ok && ts != "" {
			short = "终端: " + truncateRunes(ts, 28)
		} else if cmd, ok := strArg(args, "CommandLine", "command", "cmd"); ok {
			firstLine := strings.SplitN(strings.TrimSpace(cmd), "\n", 2)[0]
			short = "$ " + truncateRunes(firstLine, 30)
		} else {
			short = "执行终端命令"
		}
	case "search_web", "WebSearch":
		if q, ok := strArg(args, "query"); ok {
			short = "搜索: " + truncateRunes(q, 24)
		} else {
			short = "网页搜索"
		}
	case "update_steps", "TodoWrite":
		short = "更新任务清单"
	case "update_focus":
		if f, ok := strArg(args, "focus"); ok {
			short = "阶段: " + truncateRunes(f, 24)
		} else {
			short = "更新状态"
		}
	default:
		short = truncateRunes(name, 26)
	}
	return protocol.AgentToolCall{Name: name, Summary: short}
}

func strArg(m map[string]any, keys ...string) (string, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok {
				s = strings.Trim(s, `" `)
				if s != "" {
					return s, true
				}
			}
		}
	}
	return "", false
}

func (h *Hub) summarizeAntigravity(convID, path string, st os.FileInfo) (threadRecord, bool) {
	sum, msgs := h.parseAntigravityFull(convID, path, st)
	if len(msgs) == 0 && sum.Title == "" {
		return threadRecord{}, false
	}
	return threadRecord{
		summary:  sum,
		filePath: path,
		rawID:    convID,
		mtimeNs:  st.ModTime().UnixNano(),
		fileSize: st.Size(),
	}, true
}

func (h *Hub) parseAntigravityFull(convID, path string, st os.FileInfo) (protocol.AgentThreadSummary, []protocol.AgentMessage) {
	f, err := os.Open(path)
	if err != nil {
		return protocol.AgentThreadSummary{}, nil
	}
	defer f.Close()

	var (
		msgs      []protocol.AgentMessage
		firstUser string
		lastPrev  string
		model     string
		workspace string
		lastRole  string
	)

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	idx := 0
	for sc.Scan() {
		line := sc.Bytes()
		if workspace == "" && bytes.Contains(line, []byte("Active Workspaces:")) {
			if m := reWorkspaceLn.FindSubmatch(line); len(m) == 2 {
				workspace = strings.TrimSpace(string(m[1]))
			}
		}
		var raw struct {
			StepIndex int    `json:"step_index"`
			Source    string `json:"source"`
			Type      string `json:"type"`
			CreatedAt string `json:"created_at"`
			Model     string `json:"model"`
			Content   string `json:"content"`
			Thinking  string `json:"thinking"`
			ToolCalls []struct {
				Name string         `json:"name"`
				Args map[string]any `json:"args"`
			} `json:"tool_calls"`
		}
		if json.Unmarshal(line, &raw) != nil {
			continue
		}
		idx++
		ts := parseUnixTime(raw.CreatedAt, st.ModTime().Unix())

		if raw.Source == "USER_EXPLICIT" && raw.Type == "USER_INPUT" {
			txt := cleanPromptText(raw.Content)
			if txt == "" {
				continue
			}
			if firstUser == "" {
				firstUser = firstLineSummary(txt, 42)
			}
			lastPrev = firstLineSummary(txt, 68)
			lastRole = "user"
			msgs = append(msgs, protocol.AgentMessage{
				ID:        fmt.Sprintf("agy-%d", idx),
				Role:      "user",
				Text:      txt,
				Timestamp: ts,
			})
			continue
		}

		if raw.Source == "MODEL" && raw.Type == "PLANNER_RESPONSE" {
			if raw.Model != "" {
				model = raw.Model
			}
			var tcs []protocol.AgentToolCall
			for _, tc := range raw.ToolCalls {
				if workspace == "" {
					if p, ok := strArg(tc.Args, "Path"); ok && strings.HasPrefix(p, "/") && !strings.Contains(p, "/.gemini/") {
						workspace = inferProjectRoot(p)
					}
				}
				if tc.Name == "update_focus" {
					continue
				}
				tcs = append(tcs, summarizeToolCall(tc.Name, tc.Args))
			}
			txt := strings.TrimSpace(raw.Content)
			think := strings.TrimSpace(raw.Thinking)
			if txt == "" && len(tcs) == 0 && think == "" {
				continue
			}
			if txt != "" {
				lastPrev = firstLineSummary(txt, 68)
			} else if len(tcs) > 0 {
				lastPrev = tcs[len(tcs)-1].Summary
			}
			lastRole = "assistant"

			// Coalesce consecutive tool-only steps from the assistant into one clean mobile card!
			if len(msgs) > 0 && msgs[len(msgs)-1].Role == "assistant" && msgs[len(msgs)-1].Text == "" && txt == "" {
				prev := &msgs[len(msgs)-1]
				prev.ToolCalls = append(prev.ToolCalls, tcs...)
				if think != "" {
					prev.Thinking = think
				}
				prev.Timestamp = ts
				continue
			}
			if len(msgs) > 0 && msgs[len(msgs)-1].Role == "assistant" && msgs[len(msgs)-1].Text == "" && txt != "" {
				prev := &msgs[len(msgs)-1]
				prev.Text = txt
				prev.ToolCalls = append(prev.ToolCalls, tcs...)
				if think != "" {
					prev.Thinking = think
				}
				prev.Timestamp = ts
				continue
			}

			msgs = append(msgs, protocol.AgentMessage{
				ID:        fmt.Sprintf("agy-%d", idx),
				Role:      "assistant",
				Text:      txt,
				Thinking:  truncateRunes(think, 600),
				ToolCalls: tcs,
				Model:     raw.Model,
				Timestamp: ts,
			})
		}
	}

	if workspace == "" {
		workspace = h.opts.DefaultWorkspace
	}
	title := firstUser
	if title == "" {
		title = "Antigravity 会话 " + truncateRunes(convID, 8)
	}
	status := "idle"
	if time.Since(st.ModTime()) < 20*time.Second || lastRole == "user" && time.Since(st.ModTime()) < 2*time.Minute {
		status = "running"
	}

	return protocol.AgentThreadSummary{
		ThreadID:     "agy:" + convID,
		Provider:     protocol.ProviderAntigravity,
		Title:        title,
		Preview:      lastPrev,
		Model:        model,
		Workspace:    workspace,
		Status:       status,
		UpdatedAt:    st.ModTime().Unix(),
		MessageCount: len(msgs),
	}, msgs
}

func (h *Hub) summarizeClaude(rawID, path string, st os.FileInfo) (threadRecord, bool) {
	sum, msgs := h.parseClaudeFull(rawID, path, st)
	if len(msgs) == 0 {
		return threadRecord{}, false
	}
	return threadRecord{
		summary:  sum,
		filePath: path,
		rawID:    rawID,
		mtimeNs:  st.ModTime().UnixNano(),
		fileSize: st.Size(),
	}, true
}

func (h *Hub) parseClaudeFull(rawID, path string, st os.FileInfo) (protocol.AgentThreadSummary, []protocol.AgentMessage) {
	f, err := os.Open(path)
	if err != nil {
		return protocol.AgentThreadSummary{}, nil
	}
	defer f.Close()

	var (
		msgs      []protocol.AgentMessage
		firstUser string
		lastPrev  string
		model     string
		workspace string
	)

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	idx := 0
	for sc.Scan() {
		var row struct {
			Type      string          `json:"type"`
			Cwd       string          `json:"cwd"`
			Timestamp string          `json:"timestamp"`
			Message   json.RawMessage `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &row) != nil {
			continue
		}
		if workspace == "" && row.Cwd != "" {
			workspace = row.Cwd
		}
		ts := parseUnixTime(row.Timestamp, st.ModTime().Unix())
		idx++

		switch row.Type {
		case "user":
			var msg struct {
				Content any `json:"content"`
			}
			if json.Unmarshal(row.Message, &msg) != nil {
				continue
			}
			txt := extractClaudeUserText(msg.Content)
			if txt == "" {
				continue
			}
			if firstUser == "" {
				firstUser = firstLineSummary(txt, 42)
			}
			lastPrev = firstLineSummary(txt, 68)
			msgs = append(msgs, protocol.AgentMessage{
				ID:        fmt.Sprintf("cld-%d", idx),
				Role:      "user",
				Text:      txt,
				Timestamp: ts,
			})

		case "assistant":
			var msg struct {
				Model   string `json:"model"`
				Content []struct {
					Type     string         `json:"type"`
					Text     string         `json:"text"`
					Thinking string         `json:"thinking"`
					Name     string         `json:"name"`
					Input    map[string]any `json:"input"`
				} `json:"content"`
			}
			if json.Unmarshal(row.Message, &msg) != nil {
				continue
			}
			if msg.Model != "" {
				model = msg.Model
			}
			var texts []string
			var think string
			var tcs []protocol.AgentToolCall
			for _, b := range msg.Content {
				switch b.Type {
				case "text":
					if t := strings.TrimSpace(b.Text); t != "" {
						texts = append(texts, t)
					}
				case "thinking":
					if th := strings.TrimSpace(b.Thinking); th != "" {
						think = th
					}
				case "tool_use":
					tcs = append(tcs, summarizeToolCall(b.Name, b.Input))
				}
			}
			joined := strings.Join(texts, "\n\n")
			if joined == "" && len(tcs) == 0 && think == "" {
				continue
			}
			if joined != "" {
				lastPrev = firstLineSummary(joined, 68)
			} else if len(tcs) > 0 {
				lastPrev = tcs[len(tcs)-1].Summary
			}
			if len(msgs) > 0 && msgs[len(msgs)-1].Role == "assistant" && msgs[len(msgs)-1].Text == "" {
				prev := &msgs[len(msgs)-1]
				prev.Text = joined
				prev.ToolCalls = append(prev.ToolCalls, tcs...)
				if think != "" {
					prev.Thinking = truncateRunes(think, 600)
				}
				prev.Timestamp = ts
				continue
			}
			msgs = append(msgs, protocol.AgentMessage{
				ID:        fmt.Sprintf("cld-%d", idx),
				Role:      "assistant",
				Text:      joined,
				Thinking:  truncateRunes(think, 600),
				ToolCalls: tcs,
				Model:     msg.Model,
				Timestamp: ts,
			})
		}
	}

	title := firstUser
	if title == "" {
		title = "Claude 会话 " + truncateRunes(rawID, 8)
	}
	status := "idle"
	if time.Since(st.ModTime()) < 20*time.Second {
		status = "running"
	}
	return protocol.AgentThreadSummary{
		ThreadID:     "claude:" + rawID,
		Provider:     protocol.ProviderClaude,
		Title:        title,
		Preview:      lastPrev,
		Model:        model,
		Workspace:    workspace,
		Status:       status,
		UpdatedAt:    st.ModTime().Unix(),
		MessageCount: len(msgs),
	}, msgs
}

func extractClaudeUserText(content any) string {
	switch v := content.(type) {
	case string:
		return cleanPromptText(v)
	case []any:
		var parts []string
		for _, item := range v {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if m["type"] == "text" {
				if t, ok := m["text"].(string); ok {
					if ct := cleanPromptText(t); ct != "" {
						parts = append(parts, ct)
					}
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func (h *Hub) summarizeCodex(rawID, path string, st os.FileInfo) (threadRecord, bool) {
	sum, msgs := h.parseCodexFull(rawID, path, st)
	if len(msgs) == 0 {
		return threadRecord{}, false
	}
	return threadRecord{
		summary:  sum,
		filePath: path,
		rawID:    rawID,
		mtimeNs:  st.ModTime().UnixNano(),
		fileSize: st.Size(),
	}, true
}

func (h *Hub) parseCodexFull(rawID, path string, st os.FileInfo) (protocol.AgentThreadSummary, []protocol.AgentMessage) {
	f, err := os.Open(path)
	if err != nil {
		return protocol.AgentThreadSummary{}, nil
	}
	defer f.Close()

	var (
		msgs      []protocol.AgentMessage
		firstUser string
		lastPrev  string
		model     string
		workspace string
	)

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	idx := 0
	for sc.Scan() {
		line := sc.Bytes()
		if workspace == "" && bytes.Contains(line, []byte("<cwd>")) {
			if m := reCwdTag.FindSubmatch(line); len(m) == 2 {
				workspace = strings.TrimSpace(string(m[1]))
			}
		}
		var env struct {
			Timestamp string          `json:"timestamp"`
			Type      string          `json:"type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(line, &env) != nil {
			continue
		}
		ts := parseUnixTime(env.Timestamp, st.ModTime().Unix())
		idx++

		switch env.Type {
		case "event_msg":
			var p struct {
				Type           string `json:"type"`
				ThreadSettings struct {
					Model string `json:"model"`
				} `json:"thread_settings"`
			}
			if json.Unmarshal(env.Payload, &p) == nil && p.ThreadSettings.Model != "" {
				model = p.ThreadSettings.Model
			}

		case "response_item":
			var item struct {
				Type      string `json:"type"`
				Role      string `json:"role"`
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
				Content   []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			}
			if json.Unmarshal(env.Payload, &item) != nil {
				continue
			}
			if item.Type == "message" && (item.Role == "user" || item.Role == "assistant") {
				var parts []string
				for _, c := range item.Content {
					ct := cleanPromptText(c.Text)
					if ct != "" {
						parts = append(parts, ct)
					}
				}
				txt := strings.Join(parts, "\n")
				if txt == "" {
					continue
				}
				if item.Role == "user" && firstUser == "" {
					firstUser = firstLineSummary(txt, 42)
				}
				lastPrev = firstLineSummary(txt, 68)
				msgs = append(msgs, protocol.AgentMessage{
					ID:        fmt.Sprintf("cdx-%d", idx),
					Role:      item.Role,
					Text:      txt,
					Model:     model,
					Timestamp: ts,
				})
			} else if item.Type == "function_call" || item.Type == "custom_tool_call" {
				var args map[string]any
				_ = json.Unmarshal([]byte(item.Arguments), &args)
				tc := summarizeToolCall(item.Name, args)
				if len(msgs) > 0 && msgs[len(msgs)-1].Role == "assistant" {
					msgs[len(msgs)-1].ToolCalls = append(msgs[len(msgs)-1].ToolCalls, tc)
				} else {
					msgs = append(msgs, protocol.AgentMessage{
						ID:        fmt.Sprintf("cdx-%d", idx),
						Role:      "assistant",
						ToolCalls: []protocol.AgentToolCall{tc},
						Model:     model,
						Timestamp: ts,
					})
				}
			}
		}
	}

	title := firstUser
	if title == "" {
		title = "Codex 会话"
	}
	status := "idle"
	if time.Since(st.ModTime()) < 20*time.Second {
		status = "running"
	}
	return protocol.AgentThreadSummary{
		ThreadID:     "codex:" + rawID,
		Provider:     protocol.ProviderCodex,
		Title:        title,
		Preview:      lastPrev,
		Model:        model,
		Workspace:    workspace,
		Status:       status,
		UpdatedAt:    st.ModTime().Unix(),
		MessageCount: len(msgs),
	}, msgs
}

// MARK: - Native Git Diff & One-Tap File Approval/Rollback

func resolveGitBinary() string {
	if p, err := exec.LookPath("git"); err == nil {
		return p
	}
	for _, cand := range []string{
		"/opt/homebrew/bin/git",
		"/usr/local/bin/git",
		"/usr/bin/git",
		"/Users/plan/Documents/Codex/tools/git-2.56.0/bin/git",
	} {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return "git"
}

func (h *Hub) cachedChangedFileCount(workspace string) int {
	h.mu.Lock()
	if c, ok := h.gitCache[workspace]; ok && time.Since(c.at) < 4*time.Second {
		h.mu.Unlock()
		return c.count
	}
	h.mu.Unlock()

	gitBin := resolveGitBinary()
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, gitBin, "--no-optional-locks", "status", "--porcelain")
	cmd.Dir = workspace
	out, err := cmd.Output()
	cnt := 0
	if err == nil {
		for _, ln := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if strings.TrimSpace(ln) != "" {
				cnt++
			}
		}
	}
	h.mu.Lock()
	h.gitCache[workspace] = cachedGitCount{count: cnt, at: time.Now()}
	h.mu.Unlock()
	return cnt
}

func (h *Hub) InspectGitDiff(workspace string) protocol.GitDiffSnapshotPayload {
	if workspace == "" {
		workspace = h.opts.DefaultWorkspace
	}
	snap := protocol.GitDiffSnapshotPayload{Workspace: workspace}
	if workspace == "" {
		return snap
	}
	gitBin := resolveGitBinary()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	// Check if git repository
	chk := exec.CommandContext(ctx, gitBin, "rev-parse", "--is-inside-work-tree")
	chk.Dir = workspace
	if out, err := chk.Output(); err != nil || strings.TrimSpace(string(out)) != "true" {
		return snap
	}
	snap.IsRepo = true

	brCmd := exec.CommandContext(ctx, gitBin, "branch", "--show-current")
	brCmd.Dir = workspace
	if bOut, err := brCmd.Output(); err == nil {
		snap.Branch = strings.TrimSpace(string(bOut))
	}
	if snap.Branch == "" {
		snap.Branch = "main"
	}

	stCmd := exec.CommandContext(ctx, gitBin, "--no-optional-locks", "status", "--porcelain")
	stCmd.Dir = workspace
	stOut, err := stCmd.Output()
	if err != nil {
		return snap
	}

	rawLines := strings.Split(string(stOut), "\n")
	for _, raw := range rawLines {
		if len(raw) < 4 {
			continue
		}
		xy := raw[:2]
		relPath := strings.TrimSpace(raw[3:])
		if idx := strings.Index(relPath, " -> "); idx >= 0 {
			relPath = relPath[idx+4:]
		}
		relPath = strings.Trim(relPath, `"`)
		if relPath == "" || strings.HasPrefix(relPath, ".toolchains/") {
			continue
		}

		fd := protocol.GitFileDiff{
			Path:   relPath,
			Status: strings.TrimSpace(xy),
			Staged: xy[0] != ' ' && xy[0] != '?',
		}
		if fd.Status == "" {
			fd.Status = "M"
		}

		// Gather unified diff lines (handles both HEAD repos and unborn-HEAD repos!)
		var diffText string
		if xy == "??" {
			// Preview newly created untracked file cleanly
			full := filepath.Join(workspace, relPath)
			if data, err := os.ReadFile(full); err == nil && !bytes.Contains(data[:min(len(data), 512)], []byte{0}) {
				lines := strings.Split(string(data), "\n")
				if len(lines) > 80 {
					lines = lines[:80]
				}
				fd.Lines = append(fd.Lines, protocol.GitDiffLine{Kind: "hunk", Text: fmt.Sprintf("@@ 新文件 %s (%d 行预览) @@", relPath, len(lines))})
				for _, l := range lines {
					fd.Additions++
					fd.Lines = append(fd.Lines, protocol.GitDiffLine{Kind: "add", Text: "+" + l})
				}
			}
		} else {
			dCmd := exec.CommandContext(ctx, gitBin, "--no-optional-locks", "diff", "-U2", "--", relPath)
			dCmd.Dir = workspace
			dOut, _ := dCmd.Output()
			if len(dOut) == 0 {
				cCmd := exec.CommandContext(ctx, gitBin, "--no-optional-locks", "diff", "--cached", "-U2", "--", relPath)
				cCmd.Dir = workspace
				dOut, _ = cCmd.Output()
			}
			diffText = string(dOut)
			parseUnifiedDiffInto(&fd, diffText, 120)
		}

		snap.TotalAdd += fd.Additions
		snap.TotalDel += fd.Deletions
		snap.Files = append(snap.Files, fd)
		if len(snap.Files) >= 35 {
			break
		}
	}

	h.mu.Lock()
	h.gitCache[workspace] = cachedGitCount{count: len(snap.Files), at: time.Now()}
	h.mu.Unlock()
	return snap
}

func parseUnifiedDiffInto(fd *protocol.GitFileDiff, raw string, maxLines int) {
	inBody := false
	for _, ln := range strings.Split(raw, "\n") {
		if strings.HasPrefix(ln, "@@") {
			inBody = true
			if len(fd.Lines) < maxLines {
				fd.Lines = append(fd.Lines, protocol.GitDiffLine{Kind: "hunk", Text: ln})
			}
			continue
		}
		if !inBody {
			continue
		}
		if strings.HasPrefix(ln, "+") && !strings.HasPrefix(ln, "+++") {
			fd.Additions++
			if len(fd.Lines) < maxLines {
				fd.Lines = append(fd.Lines, protocol.GitDiffLine{Kind: "add", Text: ln})
			}
		} else if strings.HasPrefix(ln, "-") && !strings.HasPrefix(ln, "---") {
			fd.Deletions++
			if len(fd.Lines) < maxLines {
				fd.Lines = append(fd.Lines, protocol.GitDiffLine{Kind: "del", Text: ln})
			}
		} else if len(fd.Lines) < maxLines && ln != "" {
			fd.Lines = append(fd.Lines, protocol.GitDiffLine{Kind: "ctx", Text: ln})
		}
	}
}

func (h *Hub) ApplyGitAction(req protocol.GitFileActionRequest) (protocol.GitDiffSnapshotPayload, error) {
	h.gitMu.Lock()
	defer h.gitMu.Unlock()

	ws := req.Workspace
	if ws == "" {
		ws = h.opts.DefaultWorkspace
	}
	if ws == "" {
		return protocol.GitDiffSnapshotPayload{}, errors.New("missing workspace")
	}

	// Validate relative path stays strictly inside workspace
	var cleanRel string
	if req.Path != "" {
		cleanRel = filepath.Clean(req.Path)
		if filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") {
			return protocol.GitDiffSnapshotPayload{}, errors.New("invalid file path")
		}
	}

	gitBin := resolveGitBinary()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	runGit := func(args ...string) error {
		cmd := exec.CommandContext(ctx, gitBin, args...)
		cmd.Dir = ws
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s", strings.TrimSpace(string(out)))
		}
		return nil
	}

	switch req.Action {
	case "stage":
		if cleanRel == "" {
			return protocol.GitDiffSnapshotPayload{}, errors.New("missing path")
		}
		if err := runGit("add", "--", cleanRel); err != nil {
			return protocol.GitDiffSnapshotPayload{}, err
		}
	case "unstage":
		if cleanRel == "" {
			return protocol.GitDiffSnapshotPayload{}, errors.New("missing path")
		}
		if err := runGit("reset", "HEAD", "--", cleanRel); err != nil {
			_ = runGit("rm", "--cached", "--", cleanRel)
		}
	case "discard":
		if cleanRel == "" {
			return protocol.GitDiffSnapshotPayload{}, errors.New("missing path")
		}
		// Check if untracked first
		stCmd := exec.CommandContext(ctx, gitBin, "status", "--porcelain", "--", cleanRel)
		stCmd.Dir = ws
		stOut, _ := stCmd.Output()
		if strings.HasPrefix(strings.TrimSpace(string(stOut)), "??") {
			_ = os.Remove(filepath.Join(ws, cleanRel))
		} else {
			if err := runGit("checkout", "--", cleanRel); err != nil {
				return protocol.GitDiffSnapshotPayload{}, err
			}
		}
	case "stage_all":
		if err := runGit("add", "-A"); err != nil {
			return protocol.GitDiffSnapshotPayload{}, err
		}
	case "commit":
		msg := strings.TrimSpace(req.CommitMessage)
		if msg == "" {
			msg = "chore: commit via AnyRemote mobile"
		}
		_ = runGit("add", "-A")
		if err := runGit("commit", "-m", msg); err != nil {
			return protocol.GitDiffSnapshotPayload{}, err
		}
	default:
		return protocol.GitDiffSnapshotPayload{}, fmt.Errorf("unknown git action %q", req.Action)
	}

	h.mu.Lock()
	delete(h.gitCache, ws)
	h.mu.Unlock()
	return h.InspectGitDiff(ws), nil
}

// MARK: - Helpers

func parseUnixTime(iso string, fallback int64) int64 {
	if iso == "" {
		return fallback
	}
	if t, err := time.Parse(time.RFC3339Nano, iso); err == nil {
		return t.Unix()
	}
	if t, err := time.Parse(time.RFC3339, iso); err == nil {
		return t.Unix()
	}
	return fallback
}

func firstLineSummary(s string, maxRunes int) string {
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimSpace(strings.TrimLeft(ln, "#*- >`"))
		if ln != "" {
			return truncateRunes(ln, maxRunes)
		}
	}
	return truncateRunes(s, maxRunes)
}

func truncateRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes]) + "…"
}

func inferProjectRoot(filePath string) string {
	dir := filepath.Dir(filePath)
	for i := 0; i < 6 && dir != "/" && dir != "."; i++ {
		if st, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !st.IsDir() {
			return dir
		}
		if st, err := os.Stat(filepath.Join(dir, "package.json")); err == nil && !st.IsDir() {
			return dir
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	return filepath.Dir(filePath)
}
