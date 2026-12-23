package devname

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestGet(t *testing.T) {
	n := Get()
	if n == "" || strings.HasSuffix(n, ".local") {
		t.Fatalf("name %q", n)
	}
	if runtime.GOOS != "darwin" {
		return
	}
	if out, err := exec.Command("/usr/sbin/scutil", "--get", "ComputerName").Output(); err == nil && strings.TrimSpace(string(out)) != n {
		t.Fatalf("name %q, the Mac's is %q", n, out)
	}
}
