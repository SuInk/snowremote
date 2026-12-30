//go:build darwin && !ios

package auth

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// On macOS the device private key lives in the login keychain instead of a plaintext identity.json,
// via the /usr/bin/security command (CGO is disabled across this project, so a cgo Security.framework
// binding is not an option, and the command works for both the Mac app and the standalone anyremoted).
//
// It is only used for the default config dir: a custom --config-dir, and the temp dirs tests use, keep
// the key in the file as before, so a test run never touches the real login keychain.
//
// iOS is excluded from this build tag (ios implies darwin): the phone cannot exec, and its Go core keeps
// the key in identity.json inside the app sandbox.
const (
	keychainService = "com.snowremote.app"
	keychainAccount       = "device-identity-ed25519"
	keychainLabel         = "SnowRemote device identity"

	// securityItemNotFound is the exit status /usr/bin/security returns when an item is absent.
	securityItemNotFound = 44
)

func platformKeyStore(dir string) keyStore {
	if dir != DefaultConfigDir() {
		return nil // a custom or temp dir keeps the key in identity.json
	}
	if _, err := exec.LookPath("security"); err != nil {
		return nil
	}
	return keychainStore{service: keychainService, account: keychainAccount}
}

type keychainStore struct{ service, account string }

func (c keychainStore) load() (ed25519.PrivateKey, error) {
	key, err := loadFromKeychainService(c.service, c.account)
	if err != nil || key != nil {
		return key, err
	}
	if c.service == keychainService {
		for _, legacySvc := range []string{"net.0oq.snowremote", "net.0oq.anyremote"} {
			if legacy, lerr := loadFromKeychainService(legacySvc, c.account); lerr == nil && legacy != nil {
				_ = c.save(legacy)
				return legacy, nil
			}
		}
	}
	return nil, nil
}

func loadFromKeychainService(service, account string) (ed25519.PrivateKey, error) {
	cmd := exec.Command("/usr/bin/security", "find-generic-password",
		"-s", service, "-a", account, "-w")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == securityItemNotFound {
			return nil, nil // nothing stored yet
		}
		return nil, fmt.Errorf("reading device key from keychain: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(out.String()))
	if err != nil {
		return nil, errors.New("device key in keychain is malformed")
	}
	if len(raw) != ed25519.PrivateKeySize {
		return nil, errors.New("device key in keychain has the wrong size")
	}
	return ed25519.PrivateKey(raw), nil
}

func (c keychainStore) save(key ed25519.PrivateKey) error {
	// Delete any existing item first, then add a fresh one: updating in place (security's -U) can pop a
	// GUI "allow modify" prompt that hangs a headless daemon, while a delete and a fresh add never do.
	_ = exec.Command("/usr/bin/security", "delete-generic-password",
		"-s", c.service, "-a", c.account).Run()

	b64 := base64.StdEncoding.EncodeToString(key)
	// The command goes in on stdin (-i), not as arguments: those show in the process list, key and all.
	//
	// -A lets the apps the user runs read the item without a per-app access prompt. A locally built Mac
	// app is re-signed on every rebuild, and anyremoted may run headless, so a prompt would break both.
	// The key is still encrypted at rest and gated by the login keychain unlock.
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -s %q -a %q -D %q -A -w %s\n",
		c.service, c.account, keychainLabel, b64))
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("writing device key to keychain: %v: %s", err, strings.TrimSpace(errb.String()))
	}
	return nil
}
