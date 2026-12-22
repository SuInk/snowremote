package uiapp

import "runtime"

// keyLabel writes a shortcut of this computer the way its system does: ⌘K on a Mac, Ctrl+K on
// Windows and Linux (ui.Cmd is Ctrl there).
func keyLabel(key string) string {
	if runtime.GOOS == "darwin" {
		return "⌘" + key
	}
	return "Ctrl+" + key
}
