package terminalmcp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const logLimit = 100

type AccessEvent struct {
	Time                   time.Time
	Client, Action, Target string
	OK                     bool
}

// TargetTag lets the UI match a saved target without persisting its name or address.
func TargetTag(id string) string {
	if id == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(id)))[:12]
}

func (b *bridge) record(req *mcp.CallToolRequest, action, id string, result error) {
	if b.logDir == "" {
		return
	}
	client := "MCP"
	if req != nil {
		if info := req.ClientInfo(); info != nil {
			switch strings.ToLower(info.Name) {
			case "codex", "codex-mcp-client", "codex_cli_rs":
				client = "Codex"
			case "claude code", "claude-code", "claude-ai":
				client = "Claude Code"
			}
		}
	}
	event := AccessEvent{time.Now().UTC(), client, action, TargetTag(id), result == nil}
	if err := appendEvent(b.logDir, event); err != nil {
		fmt.Fprintln(os.Stderr, "SnowRemote: could not update MCP access log")
	}
}

func logPath(dir string) string { return filepath.Join(filepath.Dir(accessFile(dir)), "mcp-access") }

// Separate atomic files avoid read-modify-write races between stdio processes.
func appendEvent(dir string, event AccessEvent) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	name := "call-" + event.Time.UTC().Format("20060102T150405.000000000") + "-" + rand.Text() + ".json"
	if err := atomicWrite(filepath.Join(logPath(dir), name), data); err != nil {
		return err
	}
	names, err := eventFiles(dir)
	if err != nil {
		return err
	}
	for len(names) > logLimit {
		if err := os.Remove(filepath.Join(logPath(dir), names[0])); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		names = names[1:]
	}
	return nil
}

func eventFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(logPath(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), "call-") && strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

func AccessLog(dir string) ([]AccessEvent, error) {
	names, err := eventFiles(dir)
	if err != nil {
		return nil, err
	}
	var events []AccessEvent
	for i := len(names) - 1; i >= 0 && len(events) < logLimit; i-- {
		data, err := os.ReadFile(filepath.Join(logPath(dir), names[i]))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var e AccessEvent
		if err := json.Unmarshal(data, &e); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, nil
}
