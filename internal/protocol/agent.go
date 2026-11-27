package protocol

// Native Semantic AI Session & Workspace Diff Payloads

const (
	ProviderAntigravity = "antigravity"
	ProviderClaude      = "claude"
	ProviderCodex       = "codex"
)

type AgentThreadSummary struct {
	ThreadID     string `json:"thread_id"`
	Provider     string `json:"provider"` // "antigravity", "claude", "codex"
	Title        string `json:"title"`
	Preview      string `json:"preview"`
	Model        string `json:"model,omitempty"`
	Workspace    string `json:"workspace,omitempty"`
	Status       string `json:"status"` // "running", "idle"
	UpdatedAt    int64  `json:"updated_at"`
	MessageCount int    `json:"message_count"`
	ChangedFiles int    `json:"changed_files"`
}

type AgentToolCall struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
}

type AgentMessage struct {
	ID        string          `json:"id"`
	Role      string          `json:"role"` // "user", "assistant"
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking,omitempty"`
	ToolCalls []AgentToolCall `json:"tool_calls,omitempty"`
	Model     string          `json:"model,omitempty"`
	Timestamp int64           `json:"timestamp"`
	Pending   bool            `json:"pending,omitempty"`
}

type AgentThreadListPayload struct {
	Threads []AgentThreadSummary `json:"threads"`
}

type WatchAgentThreadRequest struct {
	ThreadID string `json:"thread_id"` // empty stops watching
}

type AgentThreadSnapshotPayload struct {
	Summary  AgentThreadSummary `json:"summary"`
	Messages []AgentMessage     `json:"messages"`
}

type SendAgentPromptRequest struct {
	ThreadID  string `json:"thread_id"`
	Provider  string `json:"provider,omitempty"`
	Workspace string `json:"workspace,omitempty"`
	Prompt    string `json:"prompt"`
}

type AgentPromptAckPayload struct {
	ThreadID string `json:"thread_id"`
	Delivery string `json:"delivery"` // "cli", "gui_inject", "shell"
	Note     string `json:"note"`
}

type GetGitDiffRequest struct {
	Workspace string `json:"workspace"`
}

type GitDiffLine struct {
	Kind string `json:"kind"` // "add", "del", "hunk", "ctx"
	Text string `json:"text"`
}

type GitFileDiff struct {
	Path      string        `json:"path"`
	Status    string        `json:"status"` // "M", "A", "D", "??"
	Staged    bool          `json:"staged"`
	Additions int           `json:"additions"`
	Deletions int           `json:"deletions"`
	Lines     []GitDiffLine `json:"lines,omitempty"`
}

type GitDiffSnapshotPayload struct {
	Workspace string        `json:"workspace"`
	Branch    string        `json:"branch"`
	IsRepo    bool          `json:"is_repo"`
	Files     []GitFileDiff `json:"files"`
	TotalAdd  int           `json:"total_add"`
	TotalDel  int           `json:"total_del"`
}

type GitFileActionRequest struct {
	Workspace     string `json:"workspace"`
	Action        string `json:"action"` // "stage", "unstage", "discard", "stage_all", "commit"
	Path          string `json:"path,omitempty"`
	CommitMessage string `json:"commit_message,omitempty"`
}
