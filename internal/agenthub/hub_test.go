package agenthub

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestHubParsesAllThreeProvidersAndManagesGitDiff(t *testing.T) {
	tmp := t.TempDir()
	agyRoot := filepath.Join(tmp, "brain")
	claudeRoot := filepath.Join(tmp, "claude")
	codexRoot := filepath.Join(tmp, "codex")
	wsDir := filepath.Join(tmp, "workspace")
	if err := os.MkdirAll(wsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Initialize a real temporary Git workspace with a modified file + untracked file
	gitBin := resolveGitBinary()
	runGit := func(args ...string) {
		cmd := exec.Command(gitBin, args...)
		cmd.Dir = wsDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@anyremote.dev")
	runGit("config", "user.name", "AnyRemote Test")
	if err := os.WriteFile(filepath.Join(wsDir, "server.go"), []byte("package main\n\nfunc old() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "server.go")
	runGit("commit", "-m", "init")

	// Modify server.go and add mobile_chat.go
	if err := os.WriteFile(filepath.Join(wsDir, "server.go"), []byte("package main\n\nfunc nativeMobileUI() {\n\tprintln(\"hello mobile\")\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "mobile_chat.go"), []byte("package main\n\nvar NativeMode = true\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Seed Antigravity transcript
	agyLogDir := filepath.Join(agyRoot, "conv-agy-01", ".system_generated", "logs")
	_ = os.MkdirAll(agyLogDir, 0o755)
	agyLines := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-11-26T01:40:00Z","content":"<USER_REQUEST>\n改成原生语义对话流远程控制\n</USER_REQUEST>\n<user_information>\nActive Workspaces:\n- ` + wsDir + `\n</user_information>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-11-26T01:40:05Z","model":"gemini-4-carbon-high","thinking":"先设计原生聊天卡片与 Git Diff 审批模块。","tool_calls":[{"name":"edit_file","args":{"Path":"` + filepath.Join(wsDir, "server.go") + `"}}],"content":"已完成原生会话流与代码 Diff 审批重构。"}`,
	}, "\n") + "\n"
	_ = os.WriteFile(filepath.Join(agyLogDir, "transcript.jsonl"), []byte(agyLines), 0o644)

	// 3. Seed Claude session
	cldDir := filepath.Join(claudeRoot, "-tmp-workspace")
	_ = os.MkdirAll(cldDir, 0o755)
	cldLines := strings.Join([]string{
		`{"type":"user","cwd":"` + wsDir + `","timestamp":"2026-11-26T01:35:00Z","message":{"role":"user","content":"优化弱网 WebRTC 传输"}}`,
		`{"type":"assistant","cwd":"` + wsDir + `","timestamp":"2026-11-26T01:35:08Z","message":{"model":"claude-opus-5-5","role":"assistant","content":[{"type":"thinking","thinking":"检查重传与拥塞控制参数。"},{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}},{"type":"text","text":"弱网自适应码率已通过测试。"}]}}`,
	}, "\n") + "\n"
	_ = os.WriteFile(filepath.Join(cldDir, "sess-claude-01.jsonl"), []byte(cldLines), 0o644)

	// 4. Seed Codex session
	cdxDir := filepath.Join(codexRoot, "2026", "11", "26")
	_ = os.MkdirAll(cdxDir, 0o755)
	cdxLines := strings.Join([]string{
		`{"timestamp":"2026-11-26T01:30:00Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_settings":{"model":"gpt-6.2-sol"}}}`,
		`{"timestamp":"2026-11-26T01:30:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>\n<cwd>` + wsDir + `</cwd>\n</environment_context>"},{"type":"input_text","text":"排查终端 PTY 阻塞问题"}]}}`,
		`{"timestamp":"2026-11-26T01:30:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"已将同步管道替换为 2 MiB 环形缓冲队列。"}]}}`,
	}, "\n") + "\n"
	_ = os.WriteFile(filepath.Join(cdxDir, "rollout-codex-01.jsonl"), []byte(cdxLines), 0o644)

	hub := NewHub(Options{
		AntigravityBrainDir: agyRoot,
		ClaudeProjectsDir:   claudeRoot,
		CodexSessionsDir:    codexRoot,
		DefaultWorkspace:    wsDir,
	}, nil, nil)

	threads := hub.ListThreads()
	if len(threads) != 3 {
		t.Fatalf("expected 3 discovered threads across Antigravity/Claude/Codex, got %d", len(threads))
	}

	snap, err := hub.ReadThread("agy:conv-agy-01")
	if err != nil {
		t.Fatalf("ReadThread agy failed: %v", err)
	}
	if len(snap.Messages) != 2 || snap.Messages[0].Text != "改成原生语义对话流远程控制" {
		t.Fatalf("unexpected agy messages: %+v", snap.Messages)
	}
	if snap.Summary.ChangedFiles != 2 {
		t.Fatalf("expected 2 changed files in workspace, got %d", snap.Summary.ChangedFiles)
	}

	// Verify Shell Prompt execution (`! echo ok`)
	ack, err := hub.SendPrompt(protocol.SendAgentPromptRequest{
		ThreadID:  "agy:conv-agy-01",
		Workspace: wsDir,
		Prompt:    "! echo native_shell_ok",
	})
	if err != nil || ack.Delivery != "shell" {
		t.Fatalf("SendPrompt shell failed: ack=%+v err=%v", ack, err)
	}
	deadline := time.Now().Add(3 * time.Second)
	foundShell := false
	for time.Now().Before(deadline) {
		s2, _ := hub.ReadThread("agy:conv-agy-01")
		for _, m := range s2.Messages {
			if strings.Contains(m.Text, "native_shell_ok") {
				foundShell = true
				break
			}
		}
		if foundShell {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !foundShell {
		t.Fatalf("expected shell execution output in thread overlay")
	}

	// Verify Git Diff inspection + Discard (Reject) + Stage
	diff := hub.InspectGitDiff(wsDir)
	if !diff.IsRepo || len(diff.Files) != 2 {
		t.Fatalf("expected 2 diff files, got %+v", diff)
	}
	// Reject/discard untracked mobile_chat.go
	diffAfterDiscard, err := hub.ApplyGitAction(protocol.GitFileActionRequest{
		Workspace: wsDir,
		Action:    "discard",
		Path:      "mobile_chat.go",
	})
	if err != nil || len(diffAfterDiscard.Files) != 1 {
		t.Fatalf("expected 1 file after discarding mobile_chat.go, got %+v (err=%v)", diffAfterDiscard.Files, err)
	}
	// Stage server.go
	diffAfterStage, err := hub.ApplyGitAction(protocol.GitFileActionRequest{
		Workspace: wsDir,
		Action:    "stage",
		Path:      "server.go",
	})
	if err != nil || len(diffAfterStage.Files) != 1 || !diffAfterStage.Files[0].Staged {
		t.Fatalf("expected server.go staged, got %+v (err=%v)", diffAfterStage.Files, err)
	}
}
