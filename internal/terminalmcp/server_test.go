package terminalmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/discovery"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/sshconn"
	"anyremote/internal/sshconn/sshtest"
)

func testClient(t *testing.T, cfg config) *mcp.ClientSession {
	t.Helper()
	return testLoggedClient(t, cfg, "")
}

func testLoggedClient(t *testing.T, cfg config, dir string) *mcp.ClientSession {
	t.Helper()
	b := newBridge(cfg)
	b.logDir = dir
	t.Cleanup(b.shutdown)
	s, c := mcp.NewInMemoryTransports()
	ss, err := b.server().Connect(t.Context(), s, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(t.Context(), c, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil || len(tools.Tools) != 6 {
		t.Fatalf("tools: %v %v", tools, err)
	}
	return cs
}

// A nil destination means the call must be rejected.
func call(t *testing.T, cs *mcp.ClientSession, name string, args, dst any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	body := res.Content[0].(*mcp.TextContent).Text
	if res.IsError != (dst == nil) {
		t.Fatalf("%s: unexpected result %s", name, body)
	}
	if dst != nil {
		if err := json.Unmarshal([]byte(body), dst); err != nil {
			t.Fatal(err)
		}
	}
}

func waitText(t *testing.T, cs *mcp.ClientSession, handle, want string) {
	t.Helper()
	var got string
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		var out output
		call(t, cs, "terminal_read", readArgs{handle, 500}, &out)
		got += out.Text
		if strings.Contains(got, want) {
			return
		}
		if out.Closed && !out.More {
			break
		}
	}
	t.Fatalf("did not read %q from %q", want, got)
}

func TestSSH(t *testing.T) {
	const pw = "test-secret"
	server, err := sshtest.Start(pw, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	defer server.Drop()
	dir := t.TempDir()
	st, err := sshconn.Open(filepath.Join(dir, "ssh"))
	if err != nil {
		t.Fatal(err)
	}
	save := func(kind, name string) sshconn.Host {
		h, err := st.Save(sshconn.Host{Kind: kind, Name: name, User: "tester", Addr: server.Addr, Port: server.Port, Auth: "password"})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	h := save("", "build")
	other := save("", "private")
	vnc := save(sshconn.KindVNC, "desktop")
	for _, ids := range [][]string{nil, {h.ID, h.ID}, {vnc.ID}, {"missing"}} {
		if _, err := configure(dir, nil, ids); err == nil {
			t.Fatalf("accepted %v", ids)
		}
	}
	if err := st.SetPassword(h.ID, pw); err != nil {
		t.Fatal(err)
	}
	cfg, err := configure(dir, nil, []string{h.ID})
	if err != nil {
		t.Fatal(err)
	}
	var unknown *sshconn.UnknownHostError
	if _, err := cfg.openSSH(t.Context(), cfg.targets[0]); !errors.As(err, &unknown) {
		t.Fatalf("unknown key: %v", err)
	}
	s, err := st.Dial(t.Context(), h, sshconn.Options{Trust: unknown.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	cfg, err = configure(dir, nil, []string{h.ID})
	if err != nil {
		t.Fatal(err)
	}
	cs := testLoggedClient(t, cfg, dir)
	var targets targetsResult
	call(t, cs, "targets_list", struct{}{}, &targets)
	id := "ssh:" + h.ID
	if len(targets.Targets) != 1 || targets.Targets[0].ID != id {
		t.Fatalf("targets: %+v", targets)
	}
	call(t, cs, "terminal_open", openArgs{Target: "ssh:" + other.ID}, nil)
	call(t, cs, "terminal_open", openArgs{id, "pty-1"}, nil)
	call(t, cs, "terminal_open", map[string]string{"target": id, "password": pw}, nil)
	var opened opened
	call(t, cs, "terminal_open", openArgs{Target: id}, &opened)
	waitText(t, cs, opened.Handle, "welcome")
	call(t, cs, "terminal_write", writeArgs{opened.Handle, "hello", true}, &sent{})
	waitText(t, cs, opened.Handle, "HELLO\r")
	call(t, cs, "terminal_close", handleArgs{opened.Handle}, &closed{})
	call(t, cs, "terminal_read", readArgs{Handle: opened.Handle}, nil)
	events, err := AccessLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range events {
		if e.OK && e.Target == TargetTag(id) {
			seen[e.Action] = true
		}
	}
	for _, action := range []string{"terminal_open", "terminal_read", "terminal_write", "terminal_close"} {
		if !seen[action] {
			t.Errorf("missing log for %s", action)
		}
	}
	server.SetPassword("changed")
	call(t, cs, "terminal_open", openArgs{Target: id}, nil)
	reloaded, err := sshconn.Open(filepath.Join(dir, "ssh"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := reloaded.Password(h.ID); got != pw {
		t.Fatal("MCP modified saved credentials")
	}
}

// Keep real PTYs, identity stores and sockets, but never touch the desktop.
type headless struct {
	platform.Provider
	closed chan struct{}
}

func (headless) Permissions() platform.PermissionStatus      { return platform.PermissionStatus{} }
func (headless) LockStatus() platform.ScreenLockStatus       { return platform.ScreenLockStatus{} }
func (headless) ListWindows() ([]protocol.WindowInfo, error) { return nil, nil }
func (headless) SetPreventSleep(bool) error                  { return nil }
func (h headless) Close() error {
	close(h.closed)
	return nil
}

func startHost(t *testing.T, dir string) (*host.Server, string) {
	t.Helper()
	plat := headless{closed: make(chan struct{})}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: dir, FixedPIN: "123456", Platform: plat})
	if err != nil {
		t.Fatal(err)
	}
	srv.SetClipboardSharing(false)
	srv.SetPortMapping(false)
	if err = srv.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Cancelling t.Context starts shutdown asynchronously. The host closes
	// its platform after the last connection log write, before TempDir cleanup.
	t.Cleanup(func() {
		select {
		case <-plat.closed:
		case <-time.After(5 * time.Second):
			t.Fatal("host did not close its connections")
		}
	})
	return srv, fmt.Sprintf("127.0.0.1:%d", srv.Port())
}

func TestPersistentTerminal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell")
	}
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HOME", t.TempDir())
	dir, remoteDir := t.TempDir(), t.TempDir()
	srv, ep := startHost(t, remoteDir)
	_, localEP := startHost(t, dir)
	st, err := auth.LoadOrCreateStore(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{Store: st, Endpoint: ep, ForceTCP: true, PIN: "123456"})
	if err != nil {
		t.Fatal(err)
	}
	_ = cli.Close()
	hostID := snap.Host.HostID
	var listing bytes.Buffer
	if err = inventory(dir, &listing); err != nil || !strings.Contains(listing.String(), "-host "+hostID) {
		t.Fatalf("inventory: %v %s", err, &listing)
	}
	if _, err = configure(dir, []string{"unknown=" + ep}, nil); err == nil {
		t.Fatal("accepted unknown device")
	}
	cfg, err := configure(dir, []string{hostID + "=" + ep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cs := testClient(t, cfg)
	id := "host:" + hostID
	var first opened
	call(t, cs, "terminal_open", openArgs{Target: id}, &first)
	if first.SessionID == "" {
		t.Fatal("missing session ID")
	}
	call(t, cs, "terminal_write", writeArgs{first.Handle, "x=321; echo MCP-$x", true}, &sent{})
	waitText(t, cs, first.Handle, "MCP-321")
	call(t, cs, "terminal_close", handleArgs{first.Handle}, &closed{})
	cfg, err = configure(dir, []string{hostID}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg.scanner.Upsert(discovery.DiscoveredHost{Host: snap.Host, Endpoint: ep, Source: "lan", LastSeen: time.Now()})
	cs = testClient(t, cfg)
	var list listResult
	call(t, cs, "terminal_list", listArgs{id}, &list)
	if len(list.Sessions) != 1 || list.Sessions[0].ID != first.SessionID {
		t.Fatalf("sessions: %+v", list)
	}
	call(t, cs, "terminal_open", openArgs{id, "missing"}, nil)
	var second opened
	call(t, cs, "terminal_open", openArgs{id, first.SessionID}, &second)
	waitText(t, cs, second.Handle, "MCP-321")
	call(t, cs, "terminal_write", writeArgs{second.Handle, "echo resumed-$x", true}, &sent{})
	waitText(t, cs, second.Handle, "resumed-321")
	// Pair independently in the opposite direction and use both sides at once.
	reverseStore, err := auth.LoadOrCreateStore(remoteDir, "")
	if err != nil {
		t.Fatal(err)
	}
	cli, _, err = clientconn.Connect(clientconn.ConnectOptions{Store: reverseStore, Endpoint: localEP, ForceTCP: true, PIN: "123456"})
	if err != nil {
		t.Fatal(err)
	}
	_ = cli.Close()
	localID := st.Identity().DeviceID
	reverse, err := configure(remoteDir, []string{localID + "=" + localEP}, nil)
	if err != nil {
		t.Fatal(err)
	}
	other := testClient(t, reverse)
	var back opened
	call(t, other, "terminal_open", openArgs{Target: "host:" + localID}, &back)
	call(t, other, "terminal_write", writeArgs{back.Handle, "y=123; echo reverse-$y", true}, &sent{})
	waitText(t, other, back.Handle, "reverse-123")
	if srv.DisconnectClient(st.Identity().DeviceID) == 0 {
		t.Fatal("no attached client")
	}
	call(t, cs, "terminal_open", openArgs{id, first.SessionID}, nil)
	call(t, other, "terminal_write", writeArgs{back.Handle, "echo still-$y", true}, &sent{})
	waitText(t, other, back.Handle, "still-123")
}

func TestBuffer(t *testing.T) {
	tm := newTerminal()
	p := []byte("喵")
	_, _ = tm.Write(p[:2])
	if out, _ := tm.read(t.Context(), 0); out.Text != "" {
		t.Fatalf("split character %q", out.Text)
	}
	_, _ = tm.Write(p[2:])
	if out, _ := tm.read(t.Context(), 0); out.Text != "喵" {
		t.Fatalf("character %q", out.Text)
	}
	_, _ = tm.Write(bytes.Repeat([]byte("x"), bufferSize+1))
	if out, _ := tm.read(t.Context(), 0); !out.Truncated || !out.More || len(out.Text) != readSize {
		t.Fatal("missing overflow or pagination")
	}
	tm = newTerminal()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tm.read(ctx, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("read: %v", err)
	}
	tm.finish("done")
	if out, _ := tm.read(t.Context(), time.Second); !out.Closed {
		t.Fatal("missing EOF")
	}
}
