package sshconn

import (
	"errors"
	"strconv"
	"strings"
)

// Target is a server as someone has it at hand: an ssh command from a provider's page or a guide.
type Target struct {
	Addr string
	Port int    // 0 when not said
	User string // "" when not said
	// KeyFile is the key the command signs in with (-i): its name, for the user to add that key.
	KeyFile string
	// Command: it was an ssh command, not just user@host.
	Command bool
}

var (
	// ErrNotTarget: the text names no server.
	ErrNotTarget = errors.New("sshconn: not an ssh command")
	// ErrJump: the command reaches the server through another one, which isn't supported.
	ErrJump = errors.New("sshconn: through a jump server")
)

// sshValueFlags are ssh's options that take a value (ssh(1)).
const sshValueFlags = "BbcDEeFIiJLlmOoPpQRSWw"

// ParseTarget reads "ssh -p 2222 root@example.com", "ssh://root@example.com:2222" or
// "root@example.com:2222". Options that don't say where the server is or who signs in are skipped,
// and so is a command to run there. A bare address is ErrNotTarget: there is nothing to take apart.
func ParseTarget(text string) (Target, error) {
	var t Target
	line := ""
	for _, l := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(l); line != "" {
			break
		}
	}
	for _, prompt := range []string{"$ ", "% ", "# ", "> "} { // copied with the prompt before it
		line = strings.TrimSpace(strings.TrimPrefix(line, prompt))
	}
	words, ok := shellWords(line)
	if !ok || len(words) == 0 {
		return t, ErrNotTarget
	}
	if strings.EqualFold(words[0], "ssh") {
		t.Command = true
		words = words[1:]
	}
	dest := ""
	for i := 0; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w, "-") || w == "-" {
			if dest != "" {
				break // the command to run there
			}
			dest = w
			continue
		}
		if !t.Command {
			return Target{}, ErrNotTarget
		}
		if w == "--" {
			continue
		}
		// -4v, -p2222, -p 2222: letters until one that takes a value. They may follow the server too.
		for j := 1; j < len(w); j++ {
			if !strings.ContainsRune(sshValueFlags, rune(w[j])) {
				continue
			}
			val := w[j+1:]
			if val == "" {
				if i++; i >= len(words) {
					return Target{}, ErrNotTarget
				}
				val = words[i]
			}
			if err := t.option(w[j], val); err != nil {
				return Target{}, err
			}
			break
		}
	}
	if !t.Command && len(words) != 1 {
		return Target{}, ErrNotTarget
	}
	uri := false
	if len(dest) > 6 && strings.EqualFold(dest[:6], "ssh://") {
		dest, uri = strings.TrimSuffix(dest[6:], "/"), true
	}
	at := strings.LastIndex(dest, "@")
	if !t.Command && !uri && at < 0 {
		return Target{}, ErrNotTarget
	}
	if at >= 0 {
		if at > 0 && t.User == "" {
			t.User = dest[:at]
		}
		dest = dest[at+1:]
	}
	if dest == "" || strings.ContainsAny(dest, "/\\") {
		return Target{}, ErrNotTarget
	}
	addr, port, err := splitAddr(dest)
	if err != nil {
		return Target{}, err
	}
	t.Addr = addr
	if port != 0 && t.Port == 0 {
		t.Port = port
	}
	return t, nil
}

// option takes one option of the command; as ssh does, the first value given counts.
func (t *Target) option(flag byte, val string) error {
	switch flag {
	case 'p':
		n, err := strconv.Atoi(val)
		if err != nil || n < 1 || n > 65535 {
			return ErrBadAddr
		}
		if t.Port == 0 {
			t.Port = n
		}
	case 'l':
		if t.User == "" {
			t.User = val
		}
	case 'i':
		if t.KeyFile == "" {
			t.KeyFile = val[strings.LastIndexAny(val, `/\`)+1:]
		}
	case 'J':
		return ErrJump
	case 'o':
		k, v, ok := strings.Cut(val, "=")
		if !ok {
			k, v, _ = strings.Cut(strings.TrimSpace(val), " ")
		}
		v = strings.TrimSpace(v)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "port":
			return t.option('p', v)
		case "user":
			return t.option('l', v)
		case "identityfile":
			return t.option('i', v)
		case "proxyjump", "proxycommand":
			if !strings.EqualFold(v, "none") {
				return ErrJump
			}
		}
	}
	return nil
}

// shellWords splits a command into words as a shell does, for quotes and backslashes.
func shellWords(s string) ([]string, bool) {
	var out []string
	var w strings.Builder
	in, quote := false, rune(0)
	esc := false
	for _, r := range s {
		switch {
		case esc:
			w.WriteRune(r)
			esc = false
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				w.WriteRune(r)
			}
		case r == '\\':
			esc, in = true, true
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\u00a0':
			if in {
				out = append(out, w.String())
				w.Reset()
				in = false
			}
		default:
			w.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, w.String())
	}
	return out, quote == 0
}
