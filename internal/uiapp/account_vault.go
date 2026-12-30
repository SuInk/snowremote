package uiapp

import "anyremote/internal/auth"

func dirOrDefault(dir string) string {
	if dir == "" {
		return auth.DefaultConfigDir()
	}
	return dir
}

// Preserve the existing keychain namespace for encrypted local history.
const keychainService = "AnyRemote Account"
