package catalog

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"anyremote/internal/protocol"
)

// PresetSpec defines built-in discovery and launch rules for priority AI coding apps.
type PresetSpec struct {
	ID            string
	Name          string
	Subtitle      string
	Category      protocol.AppCategory
	BundleIDs     []string
	MacAppPaths   []string
	LinuxDesktops []string
	CLICandidates []string
}

func BuiltinPresets() []PresetSpec {
	home, _ := os.UserHomeDir()
	return []PresetSpec{
		{
			ID:        "antigravity",
			Name:      "Antigravity",
			Subtitle:  "Google Antigravity Agentic IDE (GUI & agy CLI)",
			Category:  protocol.CategoryAICoding,
			BundleIDs: []string{"com.google.antigravity"},
			MacAppPaths: []string{
				"/Applications/Antigravity.app",
				filepath.Join(home, "Applications", "Antigravity.app"),
			},
			CLICandidates: []string{
				"agy",
				"/Applications/Antigravity.app/Contents/Resources/app/bin/agy",
				"/opt/homebrew/bin/agy",
				"/usr/local/bin/agy",
				filepath.Join(home, ".local", "bin", "agy"),
			},
		},
		{
			ID:        "claude",
			Name:      "Claude",
			Subtitle:  "Claude Desktop GUI & Claude Code CLI",
			Category:  protocol.CategoryAICoding,
			BundleIDs: []string{"com.anthropic.claudefordesktop"},
			MacAppPaths: []string{
				"/Applications/Claude.app",
				filepath.Join(home, "Applications", "Claude.app"),
			},
			CLICandidates: []string{
				"claude",
				filepath.Join(home, ".local", "bin", "claude"),
				filepath.Join(home, ".claude", "local", "claude"),
				"/opt/homebrew/bin/claude",
				"/usr/local/bin/claude",
			},
		},
		{
			ID:        "codex",
			Name:      "Codex",
			Subtitle:  "OpenAI Codex App GUI & Codex CLI",
			Category:  protocol.CategoryAICoding,
			BundleIDs: []string{"com.openai.codex", "com.openai.chat"},
			MacAppPaths: []string{
				"/Applications/Codex.app",
				"/Applications/ChatGPT.app",
				filepath.Join(home, "Applications", "Codex.app"),
				filepath.Join(home, "Applications", "ChatGPT.app"),
			},
			CLICandidates: []string{
				"codex",
				"/Applications/ChatGPT.app/Contents/Resources/codex-cli/bin/codex",
				"/Applications/Codex.app/Contents/Resources/codex-cli/bin/codex",
				"/opt/homebrew/bin/codex",
				"/usr/local/bin/codex",
				filepath.Join(home, ".local", "bin", "codex"),
			},
		},
		{
			ID:       "shell",
			Name:     "System Shell",
			Subtitle: "Persistent Headless Terminal (zsh / bash)",
			Category: protocol.CategoryTerminal,
			CLICandidates: []string{
				os.Getenv("SHELL"),
				"/bin/zsh",
				"/bin/bash",
				"/bin/sh",
			},
		},
	}
}

// Registry discovers installed presets, merges live OS windows per app, and launches apps/CLIs.
type Registry struct {
	presets []PresetSpec
}

func NewRegistry() *Registry {
	return &Registry{
		presets: BuiltinPresets(),
	}
}

// Snapshot builds the complete AppEntry list combining first-class presets and active GUI windows.
func (r *Registry) Snapshot(windows []protocol.WindowInfo) []protocol.AppEntry {
	entries := make([]protocol.AppEntry, 0, len(r.presets)+8)
	bundleToIdx := map[string]int{}
	nameToIdx := map[string]int{}

	for _, p := range r.presets {
		appPath, bundleID := resolveGUIApp(p)
		cliPath := resolveCLI(p.CLICandidates)
		e := protocol.AppEntry{
			ID:           p.ID,
			Name:         p.Name,
			Subtitle:     p.Subtitle,
			Category:     p.Category,
			BundleID:     bundleID,
			AppPath:      appPath,
			CLIPath:      cliPath,
			InstalledGUI: appPath != "",
			InstalledCLI: cliPath != "",
		}
		idx := len(entries)
		entries = append(entries, e)
		for _, bid := range p.BundleIDs {
			bundleToIdx[strings.ToLower(bid)] = idx
		}
		nameToIdx[strings.ToLower(p.Name)] = idx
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

	if targetPath != "" {
		return exec.Command(targetPath, req.Args...).Start()
	}
	return exec.Command(req.AppID, req.Args...).Start()
}

func resolveGUIApp(p PresetSpec) (appPath string, bundleID string) {
	if len(p.BundleIDs) > 0 {
		bundleID = p.BundleIDs[0]
	}
	if runtime.GOOS == "darwin" {
		for _, candidate := range p.MacAppPaths {
			if st, err := os.Stat(candidate); err == nil && st.IsDir() {
				// Verify bundle identifier if Info.plist is readable
				if out, err := exec.Command("defaults", "read", filepath.Join(candidate, "Contents", "Info"), "CFBundleIdentifier").Output(); err == nil {
					bid := strings.TrimSpace(string(out))
					if bid != "" {
						bundleID = bid
					}
				}
				return candidate, bundleID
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
			if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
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
