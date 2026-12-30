//go:build windows

package ptymgr

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// An update starts SnowRemote again with NUL as its standard streams, as exec.Command does here with
// the test program: the shell must still talk to its pseudo console.
func TestShellWithNulStreams(t *testing.T) {
	if os.Getenv("ANYREMOTE_NUL_STREAMS") == "" {
		out := t.TempDir() + `\result`
		cmd := exec.Command(os.Args[0], "-test.run=^TestShellWithNulStreams$")
		cmd.Env = append(os.Environ(), "ANYREMOTE_NUL_STREAMS="+out)
		err := cmd.Run()
		got, _ := os.ReadFile(out)
		if err != nil || string(got) != "ok" {
			t.Fatalf("%v: %s", err, got)
		}
		return
	}
	say := func(s string) { _ = os.WriteFile(os.Getenv("ANYREMOTE_NUL_STREAMS"), []byte(s), 0o600) }
	b, err := ptyStart("cmd.exe", nil, "", nil, 80, 25)
	if err != nil {
		say(err.Error())
		t.Fatal(err)
	}
	defer b.Kill()
	seen := make(chan string, 1)
	go func() {
		var all strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := b.Read(buf)
			all.Write(buf[:n])
			// The sum is only in the answer, not in the typed command.
			if err != nil || strings.Contains(all.String(), "4242") {
				seen <- all.String()
				return
			}
		}
	}()
	if _, err := b.Write([]byte("set /a 4000+242\r")); err != nil {
		say(err.Error())
		t.Fatal(err)
	}
	select {
	case s := <-seen:
		if !strings.Contains(s, "4242") {
			say("the shell quit: " + s)
			t.FailNow()
		}
		say("ok")
	case <-time.After(20 * time.Second):
		say("no answer from the shell")
		t.FailNow()
	}
}
