package uiapp

import (
	"bytes"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"anyremote/internal/auth"
)

// sessionVault keeps the account sign-in (accountsession.Saved, as JSON) between launches. The refresh
// token in it works once, so every save replaces the last.
type sessionVault interface {
	Load() string
	Save(sessionJSON string) // "" deletes
}

// newSessionVault is the Keychain for the Mac app proper, and a 0600 file next to the identity
// otherwise (a custom config directory: tests, or a second profile).
func newSessionVault(configDir string) sessionVault {
	if runtime.GOOS == "darwin" && configDir == "" {
		if _, err := exec.LookPath("security"); err == nil {
			return keychainVault{}
		}
	}
	return fileVault{path: filepath.Join(dirOrDefault(configDir), "account_session.json")}
}

func dirOrDefault(dir string) string {
	if dir == "" {
		return auth.DefaultConfigDir()
	}
	return dir
}

type fileVault struct{ path string }

func (v fileVault) Load() string {
	b, err := os.ReadFile(v.path)
	if err != nil {
		return ""
	}
	return string(b)
}

func (v fileVault) Save(s string) {
	if s == "" {
		_ = os.Remove(v.path)
		return
	}
	_ = os.WriteFile(v.path, []byte(s), 0o600)
}

// keychainVault keeps the sign-in as a generic password in the login Keychain, through the security
// tool. The secret goes in on security's stdin (its interactive mode), never on a command line where
// other processes could read it; hex keeps its quoting simple.
type keychainVault struct{}

const (
	keychainService = "AnyRemote Account"
	keychainAccount = "session"
)

func (keychainVault) Load() string {
	out, err := exec.Command("security", "find-generic-password", "-s", keychainService, "-a", keychainAccount, "-w").Output()
	if err != nil {
		return ""
	}
	raw, err := hex.DecodeString(strings.TrimSpace(string(out)))
	if err != nil {
		return ""
	}
	return string(raw)
}

func (keychainVault) Save(s string) {
	if s == "" {
		_ = exec.Command("security", "delete-generic-password", "-s", keychainService, "-a", keychainAccount).Run()
		return
	}
	cmd := exec.Command("security", "-i")
	cmd.Stdin = bytes.NewBufferString(`add-generic-password -U -s "` + keychainService + `" -a ` + keychainAccount + ` -w ` + hex.EncodeToString([]byte(s)) + "\n")
	_ = cmd.Run()
}
