package catalog

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"anyremote/internal/protocol"
)

// PresetSpec defines built-in discovery and launch rules for priority AI coding apps.
type PresetSpec struct {
	ID            string
	Name          string
	Subtitle      string
	Category      protocol.AppCategory
	WindowVoice   string // protocol.WindowVoiceSubmit or protocol.WindowVoiceType for GUI AI apps
	BundleIDs     []string
	AltNames      []string // other names its windows' owner goes by (e.g. "Code" for VS Code)
	MacAppPaths   []string
	WinAppPaths   []string
	LinuxBins     []string
	LinuxDesktops []string
	CLICandidates []string
}

// cliCandidates is where a command-line tool named one of names usually lives: the desktop app
// doesn't see the user's shell PATH, so the common install folders are tried too.
func cliCandidates(names ...string) []string {
	home, _ := os.UserHomeDir()
	var dirs []string
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		localAppData := os.Getenv("LOCALAPPDATA")
		dirs = []string{
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".claude", "local"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".opencode", "bin"),
			filepath.Join(home, ".amp", "bin"),
			filepath.Join(home, ".factory", "bin"),
			filepath.Join(home, ".volta", "bin"),
		}
		if appData != "" {
			dirs = append(dirs, filepath.Join(appData, "npm"))
		}
		if localAppData != "" {
			dirs = append(dirs,
				filepath.Join(localAppData, "Programs", "cursor", "resources", "app", "bin"),
				filepath.Join(localAppData, "Programs", "Antigravity", "resources", "app", "bin"),
				filepath.Join(localAppData, "Programs", "Windsurf", "resources", "app", "bin"),
				filepath.Join(localAppData, "Programs", "Microsoft VS Code", "bin"),
			)
		}
	} else {
		dirs = []string{
			filepath.Join(home, ".local", "bin"),
			"/opt/homebrew/bin",
			"/usr/local/bin",
			"/usr/bin",
			"/snap/bin",
			filepath.Join(home, ".npm-global", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".cargo", "bin"),
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".opencode", "bin"),
			filepath.Join(home, ".amp", "bin"),
			filepath.Join(home, ".factory", "bin"),
			filepath.Join(home, ".volta", "bin"),
		}
	}
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{"", ".exe", ".cmd", ".bat"}
	}
	var out []string
	for _, n := range names {
		out = append(out, n)
		for _, d := range dirs {
			for _, ext := range exts {
				out = append(out, filepath.Join(d, n+ext))
			}
		}
	}
	return out
}

// winApps returns common per-user and system-wide Windows executable install paths for an app.
func winApps(relPaths ...string) []string {
	var roots []string
	for _, env := range []string{"LOCALAPPDATA", "ProgramFiles", "ProgramFiles(x86)"} {
		if v := os.Getenv(env); v != "" {
			roots = append(roots, v)
		}
	}
	if home, _ := os.UserHomeDir(); home != "" {
		roots = append(roots, filepath.Join(home, "AppData", "Local"))
	}
	var out []string
	for _, rel := range relPaths {
		for _, r := range roots {
			out = append(out, filepath.Join(r, rel))
		}
	}
	return out
}

// macApps is where an app named one of names is installed.
func macApps(names ...string) []string {
	home, _ := os.UserHomeDir()
	var out []string
	for _, n := range names {
		out = append(out, "/Applications/"+n+".app", filepath.Join(home, "Applications", n+".app"))
	}
	return out
}

func BuiltinPresets() []PresetSpec {
	home, _ := os.UserHomeDir()
	ai := protocol.CategoryAICoding
	return []PresetSpec{
		{
			ID: "claude", Name: "Claude", Subtitle: "Claude Desktop GUI & Claude Code CLI", Category: ai,
			WindowVoice: protocol.WindowVoiceSubmit,
			BundleIDs:   []string{"com.anthropic.claudefordesktop"},
			MacAppPaths: macApps("Claude"),
			WinAppPaths: winApps(`AnthropicClaude\claude.exe`, `Programs\Claude\Claude.exe`),
			LinuxBins:   []string{"claude-desktop"},
			CLICandidates: append(cliCandidates("claude"),
				filepath.Join(home, ".claude", "local", "claude"),
				filepath.Join(home, ".claude", "local", "claude.exe")),
		},
		{
			ID: "codex", Name: "Codex", Subtitle: "OpenAI Codex App GUI & Codex CLI", Category: ai,
			WindowVoice: protocol.WindowVoiceSubmit,
			BundleIDs:   []string{"com.openai.codex", "com.openai.chat"},
			AltNames:    []string{"ChatGPT"},
			MacAppPaths: macApps("Codex", "ChatGPT"),
			WinAppPaths: winApps(`Programs\Codex\Codex.exe`, `Programs\ChatGPT\ChatGPT.exe`),
			CLICandidates: append([]string{
				"/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex",
				"/Applications/Codex.app/Contents/Resources/codex-cli/bin/codex",
			}, cliCandidates("codex")...),
		},
		{
			ID: "cursor", Name: "Cursor", Subtitle: "Cursor AI editor & cursor-agent CLI", Category: ai,
			WindowVoice:   protocol.WindowVoiceType,
			BundleIDs:     []string{"com.todesktop.230313mzl4w4u92"},
			MacAppPaths:   macApps("Cursor"),
			WinAppPaths:   winApps(`Programs\cursor\Cursor.exe`, `Cursor\Cursor.exe`),
			LinuxBins:     []string{"cursor"},
			CLICandidates: cliCandidates("cursor-agent"),
		},
		{
			ID: "antigravity", Name: "Antigravity", Subtitle: "Google Antigravity Agentic IDE (GUI & agy CLI)", Category: ai,
			WindowVoice: protocol.WindowVoiceType,
			BundleIDs:   []string{"com.google.antigravity"},
			MacAppPaths: macApps("Antigravity"),
			WinAppPaths: winApps(`Programs\Antigravity\Antigravity.exe`, `Antigravity\Antigravity.exe`),
			LinuxBins:   []string{"antigravity"},
			CLICandidates: append([]string{"/Applications/Antigravity.app/Contents/Resources/app/bin/agy"},
				cliCandidates("agy")...),
		},
		{
			ID: "windsurf", Name: "Windsurf", Subtitle: "Windsurf / Devin agentic IDE", Category: ai,
			WindowVoice: protocol.WindowVoiceType,
			BundleIDs:   []string{"com.exafunction.windsurf"},
			AltNames:    []string{"Devin", "Windsurf - Next"},
			MacAppPaths: macApps("Windsurf", "Devin"),
			WinAppPaths: winApps(`Programs\Windsurf\Windsurf.exe`, `Windsurf\Windsurf.exe`),
			LinuxBins:   []string{"windsurf"},
		},
		{
			ID: "gemini", Name: "Gemini CLI", Subtitle: "Google Gemini CLI", Category: ai,
			CLICandidates: cliCandidates("gemini"),
		},
		{
			ID: "copilot", Name: "VS Code", Subtitle: "VS Code with GitHub Copilot agent & Copilot CLI", Category: ai,
			WindowVoice:   protocol.WindowVoiceType,
			BundleIDs:     []string{"com.microsoft.VSCode", "com.microsoft.VSCodeInsiders"},
			AltNames:      []string{"Code", "Visual Studio Code", "Code - Insiders"},
			MacAppPaths:   macApps("Visual Studio Code", "Visual Studio Code - Insiders"),
			WinAppPaths:   winApps(`Programs\Microsoft VS Code\Code.exe`, `Microsoft VS Code\Code.exe`),
			LinuxBins:     []string{"code", "code-insiders"},
			CLICandidates: cliCandidates("copilot"),
		},
		{
			ID: "trae", Name: "Trae", Subtitle: "ByteDance Trae AI IDE", Category: ai,
			WindowVoice: protocol.WindowVoiceType,
			BundleIDs:   []string{"com.trae.app", "cn.trae.app"},
			AltNames:    []string{"Trae CN"},
			MacAppPaths: macApps("Trae", "Trae CN"),
			WinAppPaths: winApps(`Programs\Trae\Trae.exe`, `Programs\Trae CN\Trae CN.exe`),
			LinuxBins:   []string{"trae"},
		},
		{
			ID: "kiro", Name: "Kiro", Subtitle: "AWS Kiro agentic IDE & kiro-cli", Category: ai,
			WindowVoice:   protocol.WindowVoiceType,
			BundleIDs:     []string{"dev.kiro.desktop"},
			MacAppPaths:   macApps("Kiro"),
			WinAppPaths:   winApps(`Programs\Kiro\Kiro.exe`),
			LinuxBins:     []string{"kiro"},
			CLICandidates: cliCandidates("kiro-cli"),
		},
		{
			ID: "qoder", Name: "Qoder", Subtitle: "Alibaba Qoder agentic IDE", Category: ai,
			WindowVoice: protocol.WindowVoiceType,
			BundleIDs:   []string{"com.alibaba.qoder", "com.qoder.ide"},
			MacAppPaths: macApps("Qoder"),
			WinAppPaths: winApps(`Programs\Qoder\Qoder.exe`),
		},
		{
			ID: "codebuddy", Name: "CodeBuddy", Subtitle: "Tencent CodeBuddy IDE & CLI", Category: ai,
			WindowVoice:   protocol.WindowVoiceType,
			BundleIDs:     []string{"com.tencent.codebuddy"},
			AltNames:      []string{"CodeBuddy CN"},
			MacAppPaths:   macApps("CodeBuddy", "CodeBuddy CN"),
			WinAppPaths:   winApps(`Programs\CodeBuddy\CodeBuddy.exe`),
			CLICandidates: cliCandidates("codebuddy"),
		},
		{
			ID: "zed", Name: "Zed", Subtitle: "Zed editor with agent panel", Category: ai,
			WindowVoice: protocol.WindowVoiceType,
			BundleIDs:   []string{"dev.zed.Zed", "dev.zed.Zed-Preview"},
			MacAppPaths: macApps("Zed", "Zed Preview"),
			WinAppPaths: winApps(`Programs\Zed\Zed.exe`),
			LinuxBins:   []string{"zed", "zeditor"},
		},
		{
			ID: "warp", Name: "Warp", Subtitle: "Warp agentic terminal", Category: ai,
			WindowVoice: protocol.WindowVoiceType,
			BundleIDs:   []string{"dev.warp.Warp-Stable", "dev.warp.Warp-Preview"},
			MacAppPaths: macApps("Warp", "WarpPreview"),
			WinAppPaths: winApps(`Programs\Warp\warp.exe`),
			LinuxBins:   []string{"warp-terminal"},
		},
		{
			ID: "goose", Name: "Goose", Subtitle: "Block Goose agent (desktop & CLI)", Category: ai,
			WindowVoice:   protocol.WindowVoiceSubmit,
			BundleIDs:     []string{"com.block.goose", "ai.block.goose"},
			MacAppPaths:   macApps("Goose"),
			WinAppPaths:   winApps(`Programs\Goose\Goose.exe`, `Goose\Goose.exe`),
			LinuxBins:     []string{"goose-desktop"},
			CLICandidates: cliCandidates("goose"),
		},
		{
			ID: "opencode", Name: "OpenCode", Subtitle: "OpenCode terminal agent", Category: ai,
			WindowVoice:   protocol.WindowVoiceSubmit,
			BundleIDs:     []string{"ai.opencode.desktop", "sst.opencode"},
			MacAppPaths:   macApps("OpenCode"),
			WinAppPaths:   winApps(`Programs\OpenCode\OpenCode.exe`),
			CLICandidates: cliCandidates("opencode"),
		},
		{ID: "amp", Name: "Amp", Subtitle: "Sourcegraph Amp CLI", Category: ai, CLICandidates: cliCandidates("amp")},
		{ID: "qwen", Name: "Qwen Code", Subtitle: "Alibaba Qwen Code CLI", Category: ai, CLICandidates: cliCandidates("qwen")},
		{ID: "kimi", Name: "Kimi CLI", Subtitle: "Moonshot Kimi CLI", Category: ai, CLICandidates: cliCandidates("kimi")},
		{ID: "droid", Name: "Droid", Subtitle: "Factory Droid CLI", Category: ai, CLICandidates: cliCandidates("droid")},
		{ID: "aider", Name: "Aider", Subtitle: "Aider pair programming CLI", Category: ai, CLICandidates: cliCandidates("aider")},
		{ID: "crush", Name: "Crush", Subtitle: "Charm Crush CLI", Category: ai, CLICandidates: cliCandidates("crush")},
		{ID: "iflow", Name: "iFlow CLI", Subtitle: "iFlow CLI", Category: ai, CLICandidates: cliCandidates("iflow")},
		{
			ID:            "shell",
			Name:          "System Shell",
			Subtitle:      "Persistent Headless Terminal (zsh / bash / PowerShell)",
			Category:      protocol.CategoryTerminal,
			CLICandidates: defaultShellCandidates(),
		},
	}
}

// Registry discovers installed presets, merges live OS windows per app, and launches apps/CLIs.
type Registry struct {
	presets []PresetSpec

	mu         sync.Mutex
	resolved   []resolvedPreset // what's installed, looked up at most every resolveTTL
	at         time.Time
	refreshing bool
	ready      chan struct{}
}

type resolvedPreset struct {
	appPath, bundleID, cliPath string
}

// resolveTTL: looking for installed apps touches the filesystem, so it refreshes in the background.
const resolveTTL = 30 * time.Second

func (r *Registry) installed() []resolvedPreset {
	r.mu.Lock()
	if r.resolved != nil {
		res := r.resolved
		if time.Since(r.at) >= resolveTTL && !r.refreshing {
			r.refreshing = true
			go r.refresh()
		}
		r.mu.Unlock()
		return res
	}
	if !r.refreshing {
		r.refreshing = true
		r.ready = make(chan struct{})
		go r.refresh()
	}
	wait := r.ready
	r.mu.Unlock()
	if wait != nil {
		<-wait
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.resolved
}

func (r *Registry) refresh() {
	out := make([]resolvedPreset, len(r.presets))
	for i, p := range r.presets {
		appPath, bundleID := resolveGUIApp(p)
		out[i] = resolvedPreset{appPath: appPath, bundleID: bundleID, cliPath: resolveCLI(p.CLICandidates)}
	}
	r.mu.Lock()
	r.resolved, r.at = out, time.Now()
	r.refreshing = false
	if r.ready != nil {
		close(r.ready)
		r.ready = nil
	}
	r.mu.Unlock()
}

func NewRegistry() *Registry {
	r := &Registry{
		presets:    BuiltinPresets(),
		refreshing: true,
		ready:      make(chan struct{}),
	}
	go r.refresh()
	return r
}

// Snapshot builds the complete AppEntry list combining first-class presets and active GUI windows.
func (r *Registry) Snapshot(windows []protocol.WindowInfo) []protocol.AppEntry {
	entries := make([]protocol.AppEntry, 0, len(r.presets)+8)
	bundleToIdx := map[string]int{}
	nameToIdx := map[string]int{}

	inst := r.installed()
	for i, p := range r.presets {
		appPath, bundleID, cliPath := inst[i].appPath, inst[i].bundleID, inst[i].cliPath
		name := p.Name
		if appPath != "" && p.ID == "windsurf" {
			name = strings.TrimSuffix(filepath.Base(appPath), ".app") // Windsurf is Devin now on some Macs
		}
		e := protocol.AppEntry{
			ID:           p.ID,
			Name:         name,
			Subtitle:     p.Subtitle,
			Category:     p.Category,
			BundleID:     bundleID,
			AppPath:      appPath,
			CLIPath:      cliPath,
			InstalledGUI: appPath != "",
			InstalledCLI: cliPath != "",
			WindowVoice:  p.WindowVoice,
		}
		idx := len(entries)
		entries = append(entries, e)
		for _, bid := range append(p.BundleIDs, bundleID) {
			if bid != "" {
				bundleToIdx[strings.ToLower(bid)] = idx
			}
		}
		for _, n := range append(p.AltNames, p.Name, name) {
			nameToIdx[strings.ToLower(n)] = idx
		}
	}

	otherByKey := map[string]int{}

	for _, w := range windows {
		bid := strings.ToLower(strings.TrimSpace(w.BundleID))
		aname := strings.ToLower(strings.TrimSpace(w.AppName))

		if idx, ok := bundleToIdx[bid]; ok && bid != "" {
			w.AppID = entries[idx].ID
			entries[idx].RunningGUI = true
			entries[idx].Windows = append(entries[idx].Windows, w)
			continue
		}
		if idx, ok := nameToIdx[aname]; ok && aname != "" {
			w.AppID = entries[idx].ID
			entries[idx].RunningGUI = true
			entries[idx].Windows = append(entries[idx].Windows, w)
			continue
		}
		// Match ChatGPT.app / Codex window owner names on macOS
		if aname == "chatgpt" || strings.Contains(aname, "codex") {
			if idx, ok := nameToIdx["codex"]; ok {
				w.AppID = entries[idx].ID
				entries[idx].RunningGUI = true
				entries[idx].Windows = append(entries[idx].Windows, w)
				continue
			}
		}

		// Generic desktop app discovered dynamically from active windows
		key := bid
		if key == "" {
			key = aname
		}
		if key == "" {
			continue
		}
		idx, exists := otherByKey[key]
		if !exists {
			appID := "app:" + key
			entries = append(entries, protocol.AppEntry{
				ID:           appID,
				Name:         w.AppName,
				Subtitle:     w.BundleID,
				Category:     protocol.CategoryGeneral,
				BundleID:     w.BundleID,
				AppPath:      w.AppPath,
				InstalledGUI: true,
				RunningGUI:   true,
			})
			idx = len(entries) - 1
			otherByKey[key] = idx
		}
		w.AppID = entries[idx].ID
		entries[idx].Windows = append(entries[idx].Windows, w)
	}

	// Sort general apps alphabetically after presets
	presetCount := len(r.presets)
	if len(entries) > presetCount {
		tail := entries[presetCount:]
		sort.Slice(tail, func(i, j int) bool {
			return strings.ToLower(tail[i].Name) < strings.ToLower(tail[j].Name)
		})
	}
	return entries
}

// AppID is the ID Snapshot gives the windows of an app with this bundle ID.
func (r *Registry) AppID(bundleID string) string {
	bid := strings.ToLower(strings.TrimSpace(bundleID))
	inst := r.installed()
	for i, p := range r.presets {
		if strings.ToLower(inst[i].bundleID) == bid {
			return p.ID
		}
		for _, b := range p.BundleIDs {
			if strings.ToLower(b) == bid {
				return p.ID
			}
		}
	}
	return "app:" + bid
}

// AppIDByName is the ID Snapshot gives the windows of an app without a bundle ID.
func (r *Registry) AppIDByName(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	for _, p := range r.presets {
		for _, alt := range append([]string{p.Name}, p.AltNames...) {
			if strings.ToLower(alt) == n {
				return p.ID
			}
		}
	}
	if n == "chatgpt" || strings.Contains(n, "codex") {
		return "codex"
	}
	return "app:" + n
}

// ResolveCLICommand resolves a preset ID (e.g. "claude", "codex", "agy", "shell") to an executable path.
func (r *Registry) ResolveCLICommand(presetID string) string {
	id := strings.ToLower(strings.TrimSpace(presetID))
	if id == "agy" {
		id = "antigravity"
	}
	for _, p := range r.presets {
		if p.ID == id {
			return resolveCLI(p.CLICandidates)
		}
	}
	if p, err := exec.LookPath(presetID); err == nil {
		return p
	}
	return ""
}

// LaunchGUIApp launches a desktop GUI application (optionally opening a workspace folder).
func (r *Registry) LaunchGUIApp(req protocol.LaunchAppRequest) error {
	var targetPath, targetBundle string
	for _, p := range r.presets {
		if p.ID == req.AppID {
			targetPath, targetBundle = resolveGUIApp(p)
			break
		}
	}
	if targetBundle == "" && strings.HasPrefix(req.AppID, "app:") {
		targetBundle = strings.TrimPrefix(req.AppID, "app:")
	}

	if runtime.GOOS == "darwin" {
		var args []string
		if targetPath != "" {
			args = append(args, "-a", targetPath)
		} else if targetBundle != "" {
			args = append(args, "-b", targetBundle)
		} else {
			args = append(args, "-a", req.AppID)
		}
		if req.WorkspacePath != "" {
			args = append(args, req.WorkspacePath)
		}
		if len(req.Args) > 0 {
			args = append(args, "--args")
			args = append(args, req.Args...)
		}
		return exec.Command("open", args...).Start()
	}

	launchArgs := req.Args
	if req.WorkspacePath != "" {
		launchArgs = append([]string{req.WorkspacePath}, launchArgs...)
	}
	if targetPath != "" {
		return exec.Command(targetPath, launchArgs...).Start()
	}
	return exec.Command(req.AppID, launchArgs...).Start()
}

type cachedBundleID struct {
	modTime  time.Time
	bundleID string
}

var (
	bundleIDMu    sync.Mutex
	bundleIDCache = map[string]cachedBundleID{}
)

func readMacBundleID(appPath string) string {
	infoPath := filepath.Join(appPath, "Contents", "Info.plist")
	st, err := os.Stat(infoPath)
	if err != nil {
		return ""
	}
	bundleIDMu.Lock()
	if c, ok := bundleIDCache[infoPath]; ok && c.modTime.Equal(st.ModTime()) {
		bundleIDMu.Unlock()
		return c.bundleID
	}
	bundleIDMu.Unlock()

	var bid string
	if raw, err := os.ReadFile(infoPath); err == nil && bytes.Contains(raw, []byte("CFBundleIdentifier")) && !bytes.HasPrefix(raw, []byte("bplist")) {
		bid = extractXMLPlistString(string(raw), "CFBundleIdentifier")
	}
	if bid == "" {
		if out, err := exec.Command("defaults", "read", filepath.Join(appPath, "Contents", "Info"), "CFBundleIdentifier").Output(); err == nil {
			bid = strings.TrimSpace(string(out))
		}
	}

	bundleIDMu.Lock()
	bundleIDCache[infoPath] = cachedBundleID{modTime: st.ModTime(), bundleID: bid}
	bundleIDMu.Unlock()
	return bid
}

func extractXMLPlistString(xml, key string) string {
	needle := "<key>" + key + "</key>"
	i := strings.Index(xml, needle)
	if i < 0 {
		return ""
	}
	rest := xml[i+len(needle):]
	openTag := strings.Index(rest, "<string>")
	if openTag < 0 {
		return ""
	}
	// Make sure another <key> wasn't crossed before <string>.
	if nextKey := strings.Index(rest, "<key>"); nextKey >= 0 && nextKey < openTag {
		return ""
	}
	rest = rest[openTag+len("<string>"):]
	closeTag := strings.Index(rest, "</string>")
	if closeTag < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:closeTag])
}

func defaultShellCandidates() []string {
	if runtime.GOOS == "windows" {
		return []string{"pwsh.exe", "powershell.exe", os.Getenv("COMSPEC"), "cmd.exe"}
	}
	return []string{os.Getenv("SHELL"), "/bin/zsh", "/usr/bin/zsh", "/bin/bash", "/usr/bin/bash", "/bin/sh"}
}

func isExecutableFile(st os.FileInfo) bool {
	if st == nil || st.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return st.Mode()&0o111 != 0
}

func resolveGUIApp(p PresetSpec) (appPath string, bundleID string) {
	if len(p.BundleIDs) > 0 {
		bundleID = p.BundleIDs[0]
	}
	switch runtime.GOOS {
	case "darwin":
		for _, candidate := range p.MacAppPaths {
			if st, err := os.Stat(candidate); err == nil && st.IsDir() {
				if bid := readMacBundleID(candidate); bid != "" {
					bundleID = bid
				}
				return candidate, bundleID
			}
		}
	case "windows":
		for _, candidate := range p.WinAppPaths {
			if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
				return candidate, bundleID
			}
		}
	case "linux":
		for _, bin := range p.LinuxBins {
			if lp, err := exec.LookPath(bin); err == nil && lp != "" {
				return lp, bundleID
			}
			home, _ := os.UserHomeDir()
			for _, dir := range []string{filepath.Join(home, ".local", "bin"), "/usr/local/bin", "/usr/bin", "/snap/bin"} {
				cand := filepath.Join(dir, bin)
				if st, err := os.Stat(cand); err == nil && isExecutableFile(st) {
					return cand, bundleID
				}
			}
		}
	}
	return "", bundleID
}

func resolveCLI(candidates []string) string {
	for _, c := range candidates {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if filepath.IsAbs(c) {
			if st, err := os.Stat(c); err == nil && isExecutableFile(st) {
				return c
			}
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}
