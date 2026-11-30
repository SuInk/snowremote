package auth_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"anyremote/internal/auth"
)

func TestUnlockVaultEncryptionAndE2EETransport(t *testing.T) {
	clientDir := t.TempDir()
	hostDir := t.TempDir()

	clientStore, err := auth.LoadOrCreateStore(clientDir, "")
	if err != nil {
		t.Fatalf("client LoadOrCreateStore: %v", err)
	}
	hostStore, err := auth.LoadOrCreateStore(hostDir, "")
	if err != nil {
		t.Fatalf("host LoadOrCreateStore: %v", err)
	}

	pwd := "Sup3r$ecretMacPass_2026!"

	// 1. Test local client AES-256-GCM vault encryption & persistence
	if err := clientStore.SaveUnlockCredential("mac-01", "Office-Mac-Studio", pwd, true); err != nil {
		t.Fatalf("SaveUnlockCredential: %v", err)
	}
	rawBytes, err := os.ReadFile(filepath.Join(clientDir, "unlock_vault.json"))
	if err != nil {
		t.Fatalf("read unlock_vault.json: %v", err)
	}
	if strings.Contains(string(rawBytes), pwd) {
		t.Fatal("plaintext password leaked in unlock_vault.json")
	}

	reloaded, err := auth.LoadOrCreateStore(clientDir, "")
	if err != nil {
		t.Fatalf("reload client store: %v", err)
	}
	gotPwd, autoUnlock, ok := reloaded.GetUnlockCredential("mac-01")
	if !ok || !autoUnlock || gotPwd != pwd {
		t.Fatalf("unexpected vault roundtrip: ok=%v auto=%v got=%q", ok, autoUnlock, gotPwd)
	}

	// Toggle auto-unlock & list metadata
	if err := reloaded.SetAutoUnlock("mac-01", false); err != nil {
		t.Fatalf("SetAutoUnlock: %v", err)
	}
	metaList := reloaded.ListSavedUnlockHosts()
	if len(metaList) != 1 || metaList[0].AutoUnlock || metaList[0].Hostname != "Office-Mac-Studio" {
		t.Fatalf("unexpected ListSavedUnlockHosts: %+v", metaList)
	}

	// 2. The E2EE transport envelope: hybrid X25519 + ML-KEM-768 when the computer offers both keys.
	hostPub := hostStore.UnlockPublicKeyBase64()
	hostPQ := hostStore.UnlockPQPublicKeyBase64()
	if hostPub == "" || hostPQ == "" {
		t.Fatal("empty host unlock keys")
	}
	if again := hostStore.UnlockPQPublicKeyBase64(); again != hostPQ {
		t.Fatal("host ML-KEM unlock key is not stable")
	}
	env, err := auth.EncryptUnlockPassword(hostPub, hostPQ, pwd)
	if err != nil {
		t.Fatalf("EncryptUnlockPassword: %v", err)
	}
	if env.PQCiphertext == "" {
		t.Fatal("expected a hybrid envelope")
	}
	if strings.Contains(env.Ciphertext, pwd) {
		t.Fatal("ciphertext leaked plaintext password")
	}
	decrypted, err := hostStore.DecryptUnlockPassword(env)
	if err != nil {
		t.Fatalf("DecryptUnlockPassword: %v", err)
	}
	if decrypted != pwd {
		t.Fatalf("E2EE decrypted password mismatch: got %q want %q", decrypted, pwd)
	}

	// Wrong host must fail to decrypt
	if _, err := clientStore.DecryptUnlockPassword(env); err == nil {
		t.Fatal("expected decryption with wrong host private key to fail")
	}
	// Dropping the ML-KEM half, or swapping in another ML-KEM ciphertext, must not open it.
	stripped := env
	stripped.PQCiphertext = ""
	if _, err := hostStore.DecryptUnlockPassword(stripped); err == nil {
		t.Fatal("expected a hybrid envelope without its ML-KEM ciphertext to fail")
	}
	other, err := auth.EncryptUnlockPassword(hostPub, hostPQ, pwd)
	if err != nil {
		t.Fatal(err)
	}
	swapped := env
	swapped.PQCiphertext = other.PQCiphertext
	if _, err := hostStore.DecryptUnlockPassword(swapped); err == nil {
		t.Fatal("expected a swapped ML-KEM ciphertext to fail")
	}

	// A computer too old to offer an ML-KEM key still gets X25519 alone.
	classic, err := auth.EncryptUnlockPassword(hostPub, "", pwd)
	if err != nil || classic.PQCiphertext != "" {
		t.Fatalf("classical EncryptUnlockPassword: %v %+v", err, classic)
	}
	if got, err := hostStore.DecryptUnlockPassword(classic); err != nil || got != pwd {
		t.Fatalf("classical DecryptUnlockPassword: %q %v", got, err)
	}

	// Delete credential
	if err := reloaded.DeleteUnlockCredential("mac-01"); err != nil {
		t.Fatalf("DeleteUnlockCredential: %v", err)
	}
	if _, _, ok := reloaded.GetUnlockCredential("mac-01"); ok {
		t.Fatal("expected deleted credential to be absent")
	}
}
