package uiapp

import (
	"slices"
	"strings"
)

// The app writes its shortcuts as a Mac's (⌘K). A Windows or Linux computer reads "cmd" as Ctrl, so
// most only need another label there; the few whose keys differ are changed by remoteCombo.

// pcKeys is whether a computer with this system has a PC's keyboard (Ctrl, Alt, Win) and not a
// Mac's. A computer that doesn't say its system is taken for a Mac.
func pcKeys(os string) bool { return os == "windows" || os == "linux" }

// remoteCombo is what a Mac's shortcut is on a computer with this system; ok is false when it has
// none that works everywhere.
func remoteCombo(os, key string, mods []string) (string, []string, bool) {
	if !pcKeys(os) {
		return key, mods, true
	}
	switch {
	case key == "tab" && slices.Equal(mods, []string{"cmd"}): // the next app
		return "tab", []string{"alt"}, true
	case key == "space" && slices.Equal(mods, []string{"cmd"}): // Spotlight
		return "s", []string{"win"}, os == "windows"
	case key == "z" && slices.Equal(mods, []string{"cmd", "shift"}) && os == "windows": // redo
		return "y", []string{"cmd"}, true
	}
	return key, mods, true
}

// comboLabel writes a Mac's shortcut as the keyboard of a computer with this system has it: ⌘ + K, or
// Ctrl + K.
func comboLabel(os, key string, mods ...string) string {
	key, mods, _ = remoteCombo(os, key, mods)
	names := map[string]string{
		"cmd": "⌘", "ctrl": "Ctrl", "alt": "Alt", "shift": "Shift", "win": "Win",
		"enter": "Enter", "tab": "Tab", "space": "Space", "escape": "Esc",
	}
	if pcKeys(os) {
		names["cmd"] = "Ctrl"
	}
	var parts []string
	for _, k := range append(slices.Clone(mods), key) {
		if name, ok := names[k]; ok {
			k = name
		} else {
			k = strings.ToUpper(k)
		}
		parts = append(parts, k)
	}
	return strings.Join(parts, " + ")
}

// menuBar is the app's own menu bar, whose 远端快捷键 are those of the computer in the window in
// front. Main thread.
var menuBar struct {
	app *App   // which installed it
	os  string // the system its shortcuts are written for
}

// menuBarFollows writes the menu bar's shortcuts for a's computer, when a's window is in front.
func (a *App) menuBarFollows() {
	os := a.snapshot.Host.OS
	if menuBar.app == nil || os == menuBar.os || a.win == nil || !a.win.IsFocused() {
		return
	}
	menuBar.os = os
	menuBar.app.InstallAppMenuBar()
}
