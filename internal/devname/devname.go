// Package devname is this computer's name, as its user knows it.
package devname

import (
	"os"
	"strings"
	"sync"
	"time"
)

// keepFor is how long the name is taken as it was last read: it is asked for often, and rarely changes.
const keepFor = time.Minute

var (
	mu   sync.Mutex
	last string
	at   time.Time
)

// Get is the computer's name, "" when it has none. A Mac's is the one in 系统设置 › 通用 › 共享: its
// host name isn't the user's, as macOS takes one from the network when it finds one, and then every
// Mac may call itself "Mac" for a while.
func Get() string {
	mu.Lock()
	defer mu.Unlock()
	if last != "" && time.Since(at) < keepFor {
		return last
	}
	name := systemName()
	if name == "" {
		if last != "" { // couldn't be read this time
			name = last
		} else {
			h, _ := os.Hostname()
			name = strings.TrimSuffix(h, ".local")
		}
	}
	last, at = name, time.Now()
	return name
}
