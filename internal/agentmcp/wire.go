// Package agentmcp is the agent screen's MCP server: `anyremoted mcp` speaks MCP on stdio to an AI
// agent (Claude Code, Codex) and passes each tool call to the AnyRemote host running on this Mac,
// over a local socket only this user can open. The host does the work on the agent screen, and holds
// calls while the person has paused the agent.
package agentmcp

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// CallRequest is one tool call, MCP side to host.
type CallRequest struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args,omitempty"`
}

// CallResult is the host's answer: text for the agent, and a screenshot for the screenshot tool.
type CallResult struct {
	Text  string `json:"text,omitempty"`
	JPEG  []byte `json:"jpeg,omitempty"`
	Error string `json:"error,omitempty"`
}

// CallPath is the socket's HTTP endpoint for tool calls (POST, CallRequest → CallResult).
const CallPath = "/agent/call"

// SocketEnv names the environment variable that moves the socket elsewhere (tests, a second host).
const SocketEnv = "ANYREMOTE_AGENT_SOCKET"

// SocketPath is where the host listens for the MCP server: in the user's own AnyRemote folder.
func SocketPath() string {
	if p := os.Getenv(SocketEnv); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".anyremote", "agent.sock")
	}
	return filepath.Join(dir, "anyremote", "agent.sock")
}
