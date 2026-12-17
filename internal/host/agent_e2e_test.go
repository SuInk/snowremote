package host_test

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"anyremote/internal/agentmcp"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// agentMac is a Mac with an agent screen that records clicks.
type agentMac struct {
	mockLockableMacProvider
	on     bool
	clicks chan string
}

func (p *agentMac) StartAgentScreen(w, h int) (uint32, error) {
	p.on = true
	return 9 | protocol.DisplayStreamFlag, nil
}
func (p *agentMac) StopAgentScreen() { p.on = false }
func (p *agentMac) AgentScreenID() uint32 {
	if p.on {
		return 9 | protocol.DisplayStreamFlag
	}
	return 0
}
func (p *agentMac) AgentScreenshot(int) ([]byte, int, int, error) {
	return []byte("jpeg"), 1440, 900, nil
}
func (p *agentMac) AgentClick(x, y float64, b, n int, borrow bool) (platform.AgentHit, error) {
	p.clicks <- fmt.Sprintf("%.0f,%.0f", x, y)
	return platform.AgentHit{App: "Finder", Via: "AXOpen"}, nil
}
func (p *agentMac) AgentScroll(float64, float64, int, int) (platform.AgentHit, error) {
	return platform.AgentHit{}, nil
}
func (p *agentMac) AgentKey(string, []string, bool) (platform.AgentHit, error) {
	return platform.AgentHit{}, nil
}
func (p *agentMac) AgentType(string) (platform.AgentHit, error)    { return platform.AgentHit{}, nil }
func (p *agentMac) AgentOpenApp(string) (platform.AgentHit, error) { return platform.AgentHit{}, nil }
func (p *agentMac) AgentCloseWindow(uint32) (platform.AgentHit, error) {
	return platform.AgentHit{}, nil
}
func (p *agentMac) AgentQuitApp(string) (platform.AgentHit, error) { return platform.AgentHit{}, nil }
func (p *agentMac) AgentWindows() ([]platform.AgentWindow, error)  { return nil, nil }

// An agent's MCP call goes over the local socket to the host, which turns the agent screen on, and
// waits while the agent is paused.
func TestAgentMCPThroughHost(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ar-agent") // short: socket paths have a length limit
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "agent.sock")
	t.Setenv(agentmcp.SocketEnv, sock)

	plat := &agentMac{clicks: make(chan string, 4)}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: plat})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	for i := 0; i < 100; i++ {
		if fi, err := os.Stat(sock); err == nil {
			if fi.Mode().Perm() != 0o600 {
				t.Fatalf("socket mode %v, want 0600", fi.Mode().Perm())
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if snap := srv.Snapshot(); snap.Agent == nil || !snap.Agent.Available || snap.Agent.On {
		t.Fatalf("snapshot agent before: %+v", snap.Agent)
	}
	if err := srv.AgentControl(protocol.AgentPause); err != nil {
		t.Fatal(err)
	}

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go agentmcp.Serve(ctx, inR, outW, &agentmcp.SocketCaller{Path: sock}, "test")
	lines := make(chan string, 8)
	go func() {
		buf := make([]byte, 1<<16)
		var acc string
		for {
			n, err := outR.Read(buf)
			acc += string(buf[:n])
			for {
				i := strings.IndexByte(acc, '\n')
				if i < 0 {
					break
				}
				lines <- acc[:i]
				acc = acc[i+1:]
			}
			if err != nil {
				return
			}
		}
	}()
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"click","arguments":{"x":100,"y":200}}}`)
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","id":2,"method":"ping"}`)
	if l := <-lines; !strings.Contains(l, `"id":2`) {
		t.Fatalf("ping should answer while a call is held: %s", l)
	}
	select {
	case c := <-plat.clicks:
		t.Fatalf("clicked %s while paused", c)
	case <-time.After(150 * time.Millisecond):
	}
	if st := srv.AgentState(); st.Waiting != 1 || !st.Paused {
		t.Fatalf("state while held: %+v", st)
	}
	if err := srv.AgentControl(protocol.AgentResume); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-plat.clicks:
		if c != "100,200" {
			t.Fatalf("clicked %s", c)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("resume didn't let the click through")
	}
	if l := <-lines; !strings.Contains(l, `"id":1`) || !strings.Contains(l, "Finder") || strings.Contains(l, "isError") {
		t.Fatalf("click answer: %s", l)
	}
	st := srv.AgentState()
	if !st.On || st.Status != protocol.AIWorking || st.LastAction != "点击 (100, 200)" {
		t.Fatalf("state after the click: %+v", st)
	}
}
