package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/devicegroup"
	"anyremote/internal/host"
)

// Like allow/deny, a local command talks to the running daemon through its
// private directory. The daemon remains the sole owner of the network session.
type groupCommand struct {
	Op, Value string
	At        int64
}

// Restore cached approvals before the first LAN connection can arrive.
func prepareGroup(dir string, srv *host.Server) (*devicegroup.Client, error) {
	store, err := auth.LoadOrCreateStore(dir, "")
	if err != nil {
		return nil, err
	}
	c := devicegroup.New(store, runtime.GOOS)
	c.Changed = srv.SetGroup
	c.Accept = srv.AcceptGroup
	srv.SetGroup(c.State(), nil)
	return c, nil
}

func serveGroup(ctx context.Context, dir string, c *devicegroup.Client, srv *host.Server) {
	c.SetHost(true, srv.Permissions().HasGUI)
	go c.Run(ctx)
	go func() {
		in := filepath.Join(dir, "group-command.json")
		out := filepath.Join(dir, "group-status.json")
		defer os.Remove(out)
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		var until time.Time
		var last devicegroup.State
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			var req groupCommand
			if readJSON(in, &req) == nil {
				os.Remove(in)
				if age := time.Since(time.Unix(req.At, 0)); age >= 0 && age < 5*time.Second {
					last = devicegroup.State{}
					until = time.Now().Add(6 * time.Minute)
					c.Command(req.Op, req.Value)
				}
			}
			if time.Now().Before(until) {
				if next := c.State(); !reflect.DeepEqual(last, next) && writeJSON(out, next) == nil {
					last = next
				}
			} else if !until.IsZero() {
				os.Remove(out)
				until = time.Time{}
			}
		}
	}()
}
func pairCommand(args []string) int {
	flags := flag.NewFlagSet("snowremoted pair", flag.ExitOnError)
	dir := flags.String("config-dir", auth.DefaultConfigDir(), "Configuration directory used by the daemon")
	flags.Parse(args)
	path := filepath.Join(*dir, "group-status.json")
	os.Remove(path)
	send := func(op, value string) bool {
		if err := writeJSON(filepath.Join(*dir, "group-command.json"), groupCommand{op, value, time.Now().Unix()}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return false
		}
		return true
	}
	if code := flags.Arg(0); code != "" {
		if !send("join", code) {
			return 1
		}
	} else if !send("create", "") {
		return 1
	}
	shown := ""
	answered := false
	start := time.Now()
	for time.Since(start) < 5*time.Minute {
		time.Sleep(300 * time.Millisecond)
		var s devicegroup.State
		if readJSON(path, &s) != nil {
			if time.Since(start) > 6*time.Second {
				fmt.Fprintln(os.Stderr, "请先启动 snowremoted，检查配置目录是否一致")
				return 1
			}
			continue
		}
		if s.Code != "" && shown != s.Code {
			shown = s.Code
			fmt.Printf("匹配码 %s，5 分钟内有效（在另一台设备输入即可完成关联）\n", shown)
		}
		if s.Request != "" && !answered {
			if !send("approve", s.Request) {
				return 1
			}
			answered = true
		}
		switch s.Message {
		case "已关联":
			fmt.Println("已关联，现在可以直接从已关联设备连接这台电脑。")
			return 0
		case "", "正在连接…", "等待对方确认", "请确认关联设备":
		default:
			fmt.Fprintln(os.Stderr, s.Message)
			return 1
		}
	}
	fmt.Fprintln(os.Stderr, "关联超时")
	return 1
}
