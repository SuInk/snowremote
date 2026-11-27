package uiapp_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/agenthub"
	"anyremote/internal/host"
	"anyremote/internal/uiapp"
)

func TestNativeSemanticAgentAndDiffMobileEndToEnd(t *testing.T) {
	snapDir := os.Getenv("ANYREMOTE_MOBILE_SNAP_DIR")
	tmp := t.TempDir()
	agyRoot := filepath.Join(tmp, "brain")
	claudeRoot := filepath.Join(tmp, "claude")
	codexRoot := filepath.Join(tmp, "codex")
	wsDir := filepath.Join(tmp, "anyremote-repo")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Setup a real Git repository with modified & new files for mobile native Diff approval
	gitBin := "git"
	for _, cand := range []string{"/opt/homebrew/bin/git", "/usr/bin/git", "/Users/plan/Documents/Codex/tools/git-2.56.0/bin/git"} {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			gitBin = cand
			break
		}
	}
	runGit := func(args ...string) {
		cmd := exec.Command(gitBin, args...)
		cmd.Dir = wsDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "dev@anyremote.local")
	runGit("config", "user.name", "AnyRemote Dev")
	_ = os.WriteFile(filepath.Join(wsDir, "native_agent_ui.go"), []byte("package uiapp\n\nfunc renderOldDesktopStream() {\n\t// Legacy pixel stream\n}\n"), 0o644)
	runGit("add", "native_agent_ui.go")
	runGit("commit", "-m", "initial")

	// Create realistic uncommitted changes
	_ = os.WriteFile(filepath.Join(wsDir, "native_agent_ui.go"), []byte("package uiapp\n\nfunc renderNativeChatsTab() {\n\t// 100% Native Mobile Chat Bubbles + Collapsible Reasoning\n\trenderNativeUserBubble()\n\trenderNativeAssistantCard()\n}\n"), 0o644)
	_ = os.WriteFile(filepath.Join(wsDir, "hub.go"), []byte("package agenthub\n\n// Live parser for Antigravity, Claude, and Codex JSONL streams\nfunc DiscoverThreads() {}\n"), 0o644)

	// Seed 3 realistic AI sessions (Antigravity + Claude + Codex)
	agyLogDir := filepath.Join(agyRoot, "conv-mobile-native", ".system_generated", "logs")
	_ = os.MkdirAll(agyLogDir, 0o755)
	agyJSONL := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-11-26T01:42:00Z","content":"<USER_REQUEST>\n把远程控制改成原生语义对话流 + 代码 Diff 审批界面\n</USER_REQUEST>\n<user_information>\nActive Workspaces:\n- ` + wsDir + `\n</user_information>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-26T01:42:10Z","model":"gemini-4-carbon-high","thinking":"不再把宽屏桌面像素硬塞进手机，改为直接同步 Antigravity/Claude/Codex 结构化对话流与工作区 Git Diff 卡片。","tool_calls":[{"name":"write_file","args":{"Path":"` + filepath.Join(wsDir, "hub.go") + `"}},{"name":"edit_file","args":{"Path":"` + filepath.Join(wsDir, "native_agent_ui.go") + `"}},{"name":"run_command","args":{"toolSummary":"Run full test suite"}}],"content":"已切换为手机原生语义控制模式：\n\n- 直接渲染原生大字对话气泡、折叠思考过程与工具调用标签\n- 支持在「变更」页一键暂存确认或撤回单个文件的代码修改\n\n` + "```go\\nfunc openAgentThread(th AgentThreadSummary) {\\n    conn.WatchAgentThread(th.ThreadID)\\n}\\n```" + `"}`,
	}, "\n") + "\n"
	_ = os.WriteFile(filepath.Join(agyLogDir, "transcript.jsonl"), []byte(agyJSONL), 0o644)

	cldDir := filepath.Join(claudeRoot, "-project-diana")
	_ = os.MkdirAll(cldDir, 0o755)
	cldJSONL := strings.Join([]string{
		`{"type":"user","cwd":"/Users/plan/project/diana","timestamp":"2026-11-26T01:20:00Z","message":{"role":"user","content":"统计生产环境缓存命中率并整理表格报告"}}`,
		`{"type":"assistant","cwd":"/Users/plan/project/diana","timestamp":"2026-11-26T01:21:00Z","message":{"model":"claude-opus-5-5","role":"assistant","content":[{"type":"text","text":"已完成 28 个轮次的缓存命中率回放对比，平均命中率提升至 86.4%。"}]}}`,
	}, "\n") + "\n"
	_ = os.WriteFile(filepath.Join(cldDir, "sess-cld-99.jsonl"), []byte(cldJSONL), 0o644)

	cdxDir := filepath.Join(codexRoot, "2026", "11", "26")
	_ = os.MkdirAll(cdxDir, 0o755)
	cdxJSONL := strings.Join([]string{
		`{"timestamp":"2026-11-26T00:50:00Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol"}}}`,
		`{"timestamp":"2026-11-26T00:50:02Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"修复 WebRTC 弱网断线重连死锁"}]}}`,
		`{"timestamp":"2026-11-26T00:50:15Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"已将同步管道改为非阻塞环形缓冲，全部压测通过。"}]}}`,
	}, "\n") + "\n"
	_ = os.WriteFile(filepath.Join(cdxDir, "rollout-cdx-99.jsonl"), []byte(cdxJSONL), 0o644)

	spy := newRecordingDesktopProvider(t)
	srv, err := host.NewServer(host.Config{
		ListenAddr: "127.0.0.1:0",
		ConfigDir:  t.TempDir(),
		FixedPIN:   "135790",
		Advertise:  false,
		Platform:   spy,
		AgentHubOpts: agenthub.Options{
			AntigravityBrainDir: agyRoot,
			ClaudeProjectsDir:   claudeRoot,
			CodexSessionsDir:    codexRoot,
			DefaultWorkspace:    wsDir,
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	defer srv.Shutdown()

	app, err := uiapp.New(uiapp.Options{
		AutoStartLocalHost: false,
		SimulateMobile:     true,
		ConfigDir:          t.TempDir(),
		InitialEndpoint:    fmt.Sprintf("127.0.0.1:%d", srv.Port()),
		InitialPIN:         "135790",
	})
	if err != nil {
		t.Fatalf("uiapp.New: %v", err)
	}

	tt := ui.NewTesterWith(app.View, 412, 868, ui.TesterOptions{Dark: true})
	tt.SetScale(2.0)
	tt.SetInsets(50, 0, 28, 0)

	// 1. Connect from mobile -> Lands directly on Native Conversations Inbox ("对话")!
	if err := tt.Click("输入地址"); err != nil {
		t.Fatalf("Click 输入地址: %v", err)
	}
	if err := tt.Click("连接电脑"); err != nil {
		t.Fatalf("Click 连接电脑: %v", err)
	}
	if !pumpMobileUntil(t, tt, 4*time.Second, func() bool {
		return tt.HasText("Antigravity") && tt.HasText("Claude") && tt.HasText("Codex") && tt.HasText("2 处改动")
	}) {
		t.Fatalf("native inbox did not populate all 3 providers; texts: %v", tt.Texts())
	}
	tt.Frame()
	savePNGIfRequested(t, snapDir, "native_1_inbox.png", tt.Image())

	// 2. Tap into the Antigravity conversation -> Native Mobile Chat Bubbles + Thinking + Code Block!
	if err := tt.Click("把远程控制改成原生语义对话流 + 代码 Diff 审批界面"); err != nil {
		t.Fatalf("Click thread card: %v", err)
	}
	if !pumpMobileUntil(t, tt, 4*time.Second, func() bool {
		return tt.HasText("思考过程") && tt.HasText("编辑 native_agent_ui.go") && tt.HasText("代码片段")
	}) {
		t.Fatalf("native thread detail did not load; texts: %v", tt.Texts())
	}
	// Expand Thinking Pill
	if err := tt.Click("思考过程 · 点击展开"); err != nil {
		t.Fatalf("Click 思考过程: %v", err)
	}
	tt.Frame()
	savePNGIfRequested(t, snapDir, "native_2_chat_stream.png", tt.Image())

	// 3. Tap "审批变更 (2)" -> Opens Native Mobile Git Diff & 1-Tap Approve/Reject View!
	if err := tt.Click("审批变更 (2)"); err != nil {
		t.Fatalf("Click 审批变更: %v", err)
	}
	if !pumpMobileUntil(t, tt, 4*time.Second, func() bool {
		return tt.HasText("native_agent_ui.go") && tt.HasText("hub.go") && tt.HasText("确认暂存") && tt.HasText("撤回改动")
	}) {
		t.Fatalf("native git diff screen did not load; texts: %v", tt.Texts())
	}
	tt.Frame()
	savePNGIfRequested(t, snapDir, "native_3_git_diff.png", tt.Image())

	// 4. Test 1-Tap Stage ("确认暂存") on native_agent_ui.go!
	if err := tt.Click("确认暂存"); err != nil {
		t.Fatalf("Click 确认暂存: %v", err)
	}
	if !pumpMobileUntil(t, tt, 4*time.Second, func() bool {
		return tt.HasText("已暂存")
	}) {
		t.Fatalf("expected file to become staged ('已暂存'); texts: %v", tt.Texts())
	}
}
