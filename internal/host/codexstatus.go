package host

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"anyremote/internal/protocol"
)

// codexDesktopStatus reads what the Codex desktop app is doing from the session logs it writes
// (~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl): a task that started and hasn't completed or
// been aborted is work in progress. The app's window can't be read for this — it doesn't answer
// accessibility queries.
func codexDesktopStatus(now time.Time) protocol.AIStatus {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	var files []string
	for _, day := range []time.Time{now, now.AddDate(0, 0, -1)} {
		dir := filepath.Join(home, ".codex", "sessions", day.Format("2006"), day.Format("01"), day.Format("02"))
		m, _ := filepath.Glob(filepath.Join(dir, "rollout-*.jsonl"))
		files = append(files, m...)
	}
	for _, f := range files {
		st, err := os.Stat(f)
		// A task still running writes often; one silent for 20 minutes was left behind (the app quit).
		if err != nil || now.Sub(st.ModTime()) > 20*time.Minute {
			continue
		}
		if !isCodexDesktopSession(f) {
			continue
		}
		if lastCodexTaskEvent(f) == "task_started" {
			return protocol.AIWorking
		}
	}
	return protocol.AIIdle
}

// isCodexDesktopSession says whether the session was the desktop app's (its first line names the
// originator), not a codex CLI's — those show in their terminals instead.
func isCodexDesktopSession(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64*1024)
	line, err := r.ReadSlice('\n')
	if err != nil && len(line) == 0 {
		return false
	}
	var head struct {
		Type    string `json:"type"`
		Payload struct {
			Originator string `json:"originator"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &head) != nil || head.Type != "session_meta" {
		return true // an older log without the header: count it
	}
	return head.Payload.Originator == "" || strings.Contains(strings.ToLower(head.Payload.Originator), "desktop")
}

// lastCodexTaskEvent is the last of task_started, task_complete and turn_aborted in the log.
func lastCodexTaskEvent(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	const tail = 512 * 1024
	if st, err := f.Stat(); err == nil && st.Size() > tail {
		_, _ = f.Seek(st.Size()-tail, io.SeekStart)
	}
	data, _ := io.ReadAll(f)
	lines := bytes.Split(data, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		ln := lines[i]
		if !bytes.Contains(ln, []byte(`"event_msg"`)) {
			continue
		}
		for _, k := range []string{"task_started", "task_complete", "turn_aborted"} {
			if bytes.Contains(ln, []byte(`"type":"`+k+`"`)) {
				return k
			}
		}
	}
	return ""
}
