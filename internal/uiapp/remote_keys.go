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

// comboLabel writes a Mac's shortcut as the keyboard of a computer with this system has it: ⌘K or
// Ctrl+K, and with spaced ⌘ + K or Ctrl + K.
func comboLabel(os string, spaced bool, key string, mods ...string) string {
	key, mods, _ = remoteCombo(os, key, mods)
	symbols := !spaced && !pcKeys(os)
	names := map[string]string{"cmd": "⌘", "ctrl": "Ctrl", "alt": "Alt", "shift": "Shift", "win": "Win"}
	keys := map[string]string{"enter": "Enter", "tab": "Tab", "space": "Space", "escape": "Esc"}
	if symbols {
		names["ctrl"], names["alt"], names["shift"], keys["enter"] = "⌃", "⌥", "⇧", "⏎"
	} else if pcKeys(os) {
		names["cmd"] = "Ctrl"
	}
	var parts []string
	for _, m := range mods {
		parts = append(parts, names[m])
	}
	if name, ok := keys[key]; ok {
		key = name
	} else {
		key = strings.ToUpper(key)
	}
	parts = append(parts, key)
	switch {
	case symbols:
		return strings.Join(parts, "")
	case spaced:
		return strings.Join(parts, " + ")
	}
	return strings.Join(parts, "+")
}

// remoteLabel is comboLabel for the connected computer.
func (a *App) remoteLabel(spaced bool, key string, mods ...string) string {
	return comboLabel(a.snapshot.Host.OS, spaced, key, mods...)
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
