package host

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"anyremote/internal/protocol"
)

const windowRestoreLedgerFile = "window_restore_ledger.json"

type windowRestoreEntry struct {
	WindowID uint32  `json:"window_id"`
	PID      int     `json:"pid,omitempty"`
	AppName  string  `json:"app_name,omitempty"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	HasPos   bool    `json:"has_pos"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
}

type windowRestoreLedger struct {
	HostPID int                  `json:"host_pid"`
	Windows []windowRestoreEntry `json:"windows"`
}

func (s *Server) windowLedgerPath() string {
	if s.cfg.ConfigDir == "" {
		return ""
	}
	return filepath.Join(s.cfg.ConfigDir, windowRestoreLedgerFile)
}

// snapshotWindowLedgerLocked returns a serializable snapshot of currently tracked resized windows.
// Caller must hold s.winRestoreMu.
func (s *Server) snapshotWindowLedgerLocked() windowRestoreLedger {
	ledger := windowRestoreLedger{HostPID: os.Getpid()}
	if len(s.origWindows) == 0 {
		return ledger
	}
	ledger.Windows = make([]windowRestoreEntry, 0, len(s.origWindows))
	for _, item := range s.origWindows {
		ledger.Windows = append(ledger.Windows, windowRestoreEntry{
			WindowID: item.WindowID,
			PID:      item.PID,
			AppName:  item.AppName,
			X:        item.X,
			Y:        item.Y,
			HasPos:   item.HasPos,
			Width:    item.Width,
			Height:   item.Height,
		})
	}
	return ledger
}

func (s *Server) writeWindowLedger(ledger windowRestoreLedger) {
	path := s.windowLedgerPath()
	if path == "" {
		return
	}
	if len(ledger.Windows) == 0 {
		_ = os.Remove(path)
		return
	}
	data, err := json.Marshal(ledger)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
	}
}

// recoverPendingWindowLedger restores windows left resized by an earlier host process that exited
// unexpectedly (crash or SIGKILL). Matching PID/AppName avoids touching recycled window IDs.
func (s *Server) recoverPendingWindowLedger() {
	path := s.windowLedgerPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var ledger windowRestoreLedger
	if err := json.Unmarshal(data, &ledger); err != nil {
		_ = os.Remove(path)
		return
	}
	if ledger.HostPID > 0 && ledger.HostPID != os.Getpid() && isHostProcessAlive(ledger.HostPID) {
		return
	}
	if len(ledger.Windows) == 0 {
		_ = os.Remove(path)
		return
	}
	wins, err := s.plat.ListWindows()
	if err != nil {
		return
	}
	byID := make(map[uint32]protocol.WindowInfo, len(wins))
	for _, w := range wins {
		byID[w.WindowID] = w
	}
	restored := 0
	for _, entry := range ledger.Windows {
		w, ok := byID[entry.WindowID]
		if !ok || isSelfSnowRemoteWindow(w) {
			continue
		}
		if entry.PID > 0 && w.PID > 0 && entry.PID != w.PID {
			continue
		}
		if entry.AppName != "" && w.AppName != "" && entry.AppName != w.AppName {
			continue
		}
		s.restoreWindow(savedWindowBounds{
			WindowID: entry.WindowID,
			PID:      entry.PID,
			AppName:  entry.AppName,
			X:        entry.X,
			Y:        entry.Y,
			HasPos:   entry.HasPos,
			Width:    entry.Width,
			Height:   entry.Height,
		})
		restored++
	}
	_ = os.Remove(path)
	if restored > 0 {
		log.Printf("主机: 上次退出前有 %d 个窗口未还原，已自动恢复", restored)
	}
}
