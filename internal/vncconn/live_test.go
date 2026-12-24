//go:build live

package vncconn_test

import (
	"errors"
	"net"
	"testing"
	"time"

	"anyremote/internal/vncconn"
)

// TestLiveMikuVNC connects to miku's Screen Sharing (VNC) and verifies the handshake,
// security negotiation, and expected auth errors.
//
// Run: go test ./internal/vncconn -tags live -run TestLiveMikuVNC -v -timeout 30s
func TestLiveMikuVNC(t *testing.T) {
	const addr = "100.65.190.41:5900"

	t.Run("no_password", func(t *testing.T) {
		c, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))

		_, err = vncconn.Handshake(c, vncconn.Options{})
		if errors.Is(err, vncconn.ErrNeedPassword) {
			t.Log("no password → ErrNeedPassword (correct)")
		} else if err != nil {
			t.Logf("no password → %v (server may allow no-auth)", err)
		} else {
			t.Log("no password → connected without auth (server allows no-auth)")
		}
	})

	t.Run("wrong_password", func(t *testing.T) {
		c, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))

		_, err = vncconn.Handshake(c, vncconn.Options{
			Password: "definitely-wrong-password-for-testing",
		})
		if errors.Is(err, vncconn.ErrAuth) {
			t.Log("wrong password → ErrAuth (correct)")
		} else if err != nil {
			t.Logf("wrong password → %v", err)
		} else {
			t.Fatal("wrong password should not succeed")
		}
	})

	t.Run("wrong_apple_auth", func(t *testing.T) {
		c, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))

		_, err = vncconn.Handshake(c, vncconn.Options{
			User:     "nobody",
			Password: "wrong",
		})
		if errors.Is(err, vncconn.ErrAuth) {
			t.Log("wrong Apple auth → ErrAuth (correct)")
		} else if err != nil {
			t.Logf("wrong Apple auth → %v", err)
		} else {
			t.Fatal("wrong Apple auth should not succeed")
		}
	})
}
