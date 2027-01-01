package sshconn

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// InstallKeyResult describes the outcome of adding a public key to a connected SSH server.
type InstallKeyResult struct {
	OK            bool   `json:"ok"`
	AlreadyExists bool   `json:"already_exists,omitempty"`
	Path          string `json:"path,omitempty"`
	Message       string `json:"message,omitempty"`
}

// installPublicKeyScript runs via POSIX sh (compatible with BusyBox ash on OpenWrt, bash, zsh, dash).
// The authorized_keys line is passed over stdin to avoid any shell quoting or injection issues.
// On OpenWrt/Dropbear hosts where /etc/dropbear is writable, it targets /etc/dropbear/authorized_keys;
// otherwise it targets ~/.ssh/authorized_keys.
const installPublicKeyScript = `sh -c '
set -e
IFS= read -r KEY || exit 2
set -- $KEY
[ $# -ge 2 ] || exit 2
KEY_MATCH="$1 $2"

if [ -d /etc/dropbear ] && (command -v dropbear >/dev/null 2>&1 || [ -f /etc/dropbear/authorized_keys ]) && ([ -w /etc/dropbear/authorized_keys ] || ([ ! -e /etc/dropbear/authorized_keys ] && [ -w /etc/dropbear ])); then
	FILE="/etc/dropbear/authorized_keys"
else
	DIR="${HOME:-.}/.ssh"
	FILE="$DIR/authorized_keys"
	umask 077
	mkdir -p "$DIR"
	chmod 700 "$DIR"
fi

if [ -f "$FILE" ] && grep -F -q -- "$KEY_MATCH" "$FILE" 2>/dev/null; then
	printf "EXISTS:%s\n" "$FILE"
	exit 0
fi

umask 077
if [ -s "$FILE" ] && [ -n "$(tail -c 1 "$FILE" 2>/dev/null || true)" ]; then
	printf "\n" >> "$FILE"
fi
printf "%s\n" "$KEY" >> "$FILE"
chmod 600 "$FILE"
printf "INSTALLED:%s\n" "$FILE"
'`

// normalizeAuthorizedKey validates and canonicalizes a single-line OpenSSH public key.
func normalizeAuthorizedKey(pubKey string) (string, error) {
	line := strings.TrimSpace(pubKey)
	if line == "" || strings.ContainsAny(line, "\r\n") {
		return "", errors.New("公钥格式无效")
	}
	if _, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line)); err != nil {
		return "", errors.New("公钥格式无效")
	}
	return line, nil
}

// InstallPublicKey appends pubKey to the remote server's authorized_keys over the existing SSH
// connection (exec channel beside the shell), deduplicating by key type + body.
func (s *Session) InstallPublicKey(pubKey string) (InstallKeyResult, error) {
	if s == nil {
		return InstallKeyResult{}, errors.New("连接已断开")
	}
	select {
	case <-s.done:
		return InstallKeyResult{}, errors.New("连接已断开")
	default:
	}
	line, err := normalizeAuthorizedKey(pubKey)
	if err != nil {
		return InstallKeyResult{}, err
	}
	sess, err := s.client.NewSession()
	if err != nil {
		return InstallKeyResult{}, fmt.Errorf("无法打开远程命令通道：%w", err)
	}
	defer sess.Close()
	sess.Stdin = bytes.NewReader([]byte(line + "\n"))
	out, err := sess.CombinedOutput(installPublicKeyScript)
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail != "" {
			return InstallKeyResult{}, fmt.Errorf("添加公钥失败：%s", detail)
		}
		return InstallKeyResult{}, fmt.Errorf("添加公钥失败：%w", err)
	}
	return parseInstallKeyOutput(string(out))
}

func parseInstallKeyOutput(out string) (InstallKeyResult, error) {
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimSpace(raw)
		if p, ok := strings.CutPrefix(line, "INSTALLED:"); ok {
			return InstallKeyResult{OK: true, Path: strings.TrimSpace(p)}, nil
		}
		if p, ok := strings.CutPrefix(line, "EXISTS:"); ok {
			return InstallKeyResult{OK: true, AlreadyExists: true, Path: strings.TrimSpace(p)}, nil
		}
	}
	return InstallKeyResult{}, fmt.Errorf("未能确认公钥是否写入（%s）", strings.TrimSpace(out))
}
