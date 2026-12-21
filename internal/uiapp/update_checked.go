package uiapp

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
)

// updateCheck is update-checked.json: the last check the app made itself. The updater plugin only
// knows of those made through its window.
type updateCheck struct {
	At    time.Time `json:"at"`
	Found string    `json:"found,omitempty"` // the newer version, "" when up to date
}

var (
	checkMu     sync.Mutex
	ownCheck    updateCheck
	checkNotify func() // draws the settings again
)

func loadUpdateCheck() {
	var k updateCheck
	if b, err := os.ReadFile(updatePath("update-checked.json")); err == nil {
		_ = json.Unmarshal(b, &k)
	}
	if k.Found == shownVersion() {
		k.Found = "" // installed since
	}
	checkMu.Lock()
	ownCheck = k
	checkMu.Unlock()
}

// checkForUpdate asks for a newer version, nil when there is none, and remembers when.
func checkForUpdate(ctx context.Context) (*mygo.Update, error) {
	up, err := mygo.Updater.Check(ctx)
	if err != nil {
		return nil, err
	}
	k := updateCheck{At: time.Now()}
	if up != nil {
		k.Found = up.Version
	}
	recordUpdateCheck(k)
	return up, nil
}

func recordUpdateCheck(k updateCheck) {
	checkMu.Lock()
	ownCheck = k
	notify := checkNotify
	checkMu.Unlock()
	b, _ := json.Marshal(k)
	_ = os.MkdirAll(updateDataDir(), 0o755)
	if err := os.WriteFile(updatePath("update-checked.json"), b, 0o644); err != nil {
		log.Printf("updates: saving the time of the check: %v", err)
	}
	if notify != nil {
		notify()
	}
}

// updateStatus is what 设置 shows: the newer version, if there is one, and when that was checked.
func updateStatus() (available string, last time.Time) {
	checkMu.Lock()
	own := ownCheck
	checkMu.Unlock()
	return latestCheck(own, updateCheck{At: updater.LastCheck(), Found: updater.AvailableVersion()})
}

// latestCheck is the later of the app's own check and the update window's.
func latestCheck(own, window updateCheck) (string, time.Time) {
	if own.At.After(window.At) {
		return own.Found, own.At
	}
	return window.Found, window.At
}
