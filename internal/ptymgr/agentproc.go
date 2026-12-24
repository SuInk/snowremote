package ptymgr

import (
	"path/filepath"
	"strings"
)

// knownAgentBins lists executable names for all built-in catalog AI CLIs and common terminal coding agents.
var knownAgentBins = map[string]bool{
	"claude":             true,
	"claude-code":        true,
	"codex":              true,
	"cursor-agent":       true,
	"agy":                true,
	"antigravity":        true,
	"gemini":             true,
	"gemini-cli":         true,
	"copilot":            true,
	"github-copilot-cli": true,
	"kiro-cli":           true,
	"codebuddy":          true,
	"goose":              true,
	"opencode":           true,
	"amp":                true,
	"qwen":               true,
	"qwen-code":          true,
	"kimi":               true,
	"kimi-cli":           true,
	"droid":              true,
	"aider":              true,
	"crush":              true,
	"iflow":              true,
	"cline":              true,
	"roo":                true,
	"openhands":          true,
	"plandex":            true,
	"mentat":             true,
	"kimi-code":          true,
	"pi":                 true,
	"grok":               true,
	"vibe":               true, // Mistral Vibe
	"devin":              true,
	"auggie":             true,
	"kilo":               true,
	"kilocode":           true,
	"qodercli":           true,
	"trae-cli":           true,
	"junie":              true,
	"rovodev":            true,
	"mcode":              true, // MiniMax Code
	"omp":                true, // Oh My Pi
	"dsh":                true, // DeepSeek Harness
	"command-code":       true,
	"kimchi":             true,
	"codebuff":           true,
	"nanocoder":          true,
	"openclaw":           true,
	"hermes-agent":       true,
	"claurst":            true,
	"prime-agent":        true,
}

// knownRemoteBins are terminal multiplexers and remote shells where an AI agent may run on the far end.
var knownRemoteBins = map[string]bool{
	"ssh":         true,
	"mosh-client": true,
	"tmux":        true,
	"screen":      true,
	"docker":      true,
	"podman":      true,
	"kubectl":     true,
	"wsl":         true,
}

// agentPackageHints match script paths when an AI CLI runs under node/python/bun/npx/uvx.
var agentPackageHints = []string{
	"claude-code", "/claude/",
	"@openai/codex", "/codex/",
	"@google/gemini-cli", "/gemini-cli/",
	"cursor-agent",
	"kiro-cli",
	"codebuddy",
	"/opencode", "opencode-ai",
	"/aider", "aider-chat",
	"@sourcegraph/amp", "/amp/",
	"qwen-code", "/qwen/",
	"kimi-cli", "/kimi/",
	"@charmland/crush", "/crush/",
	"/goose/",
	"/droid/",
	"/iflow",
	"pi-coding-agent",
	"mistral-vibe",
	"@augmentcode/auggie",
	"@kilocode/cli",
	"@github/copilot",
	"@minimax-ai/code",
	"command-code",
	"/codebuff",
}

func cleanBinName(arg string) string {
	arg = strings.TrimSpace(strings.Trim(arg, `"'`))
	if arg == "" {
		return ""
	}
	// Support Windows backslashes even when cross-tested on Unix.
	if i := strings.LastIndexAny(arg, `/\`); i >= 0 {
		arg = arg[i+1:]
	}
	arg = strings.ToLower(filepath.Base(arg))
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1", ".js", ".mjs", ".cjs", ".py"} {
		arg = strings.TrimSuffix(arg, ext)
	}
	return arg
}

func isRuntimeWrapper(base string) bool {
	switch base {
	case "node", "nodejs", "bun", "deno", "npx", "pnpx", "bunx", "uv", "uvx", "pipx", "env",
		"sh", "bash", "zsh", "dash", "fish", "cmd", "pwsh", "powershell":
		return true
	}
	return strings.HasPrefix(base, "python") || strings.HasPrefix(base, "ruby")
}

// classifyArgv inspects a process's argv and reports whether it is a local AI agent CLI or a
// remote/multiplexed session (ssh, tmux, container exec) that might host one.
func classifyArgv(args []string) (agent, remote bool) {
	for i, raw := range args {
		tok := strings.TrimSpace(raw)
		if tok == "" {
			continue
		}
		if i > 0 && strings.HasPrefix(tok, "-") {
			continue
		}
		if i > 0 && strings.Contains(tok, "=") && !strings.ContainsAny(tok, `/\`) {
			continue // env VAR=val
		}
		base := cleanBinName(tok)
		if knownAgentBins[base] {
			return true, false
		}
		if i == 0 && knownRemoteBins[base] {
			return false, true
		}
		low := strings.ToLower(strings.ReplaceAll(tok, `\`, "/"))
		for _, hint := range agentPackageHints {
			if strings.Contains(low, hint) {
				return true, false
			}
		}
		if !isRuntimeWrapper(base) {
			break
		}
	}
	return false, false
}

// isWaitingShell reports whether args are those of a shell that takes commands from the user, rather
// than one that runs a script or a single command.
func isWaitingShell(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch base := strings.TrimPrefix(cleanBinName(args[0]), "-"); base {
	case "sh", "bash", "zsh", "dash", "fish", "ksh", "tcsh", "csh", "nu", "xonsh", "elvish":
		for _, a := range args[1:] {
			if !strings.HasPrefix(a, "-") || !strings.HasPrefix(a, "--") && strings.Contains(a, "c") {
				return false
			}
		}
		return true
	case "pwsh", "powershell", "cmd":
		for _, a := range args[1:] {
			low := strings.ToLower(strings.TrimLeft(a, "-/"))
			if low == "c" || low == "k" || strings.HasPrefix(low, "command") || strings.HasPrefix(low, "file") || low == "f" {
				return false
			}
		}
		return true
	}
	return false
}

// isAgentCommand reports whether a session's root command line directly launches a known AI agent CLI.
func isAgentCommand(cmdLine string) bool {
	fields := strings.Fields(cmdLine)
	if len(fields) == 0 {
		return false
	}
	agent, _ := classifyArgv(fields)
	return agent
}
