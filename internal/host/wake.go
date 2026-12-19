package host

import (
	"log"
	"sync"
	"time"

	"anyremote/internal/protocol"
	"anyremote/internal/wol"
)

// 远程唤醒: the computer says how to wake it (its interfaces' MACs), and, while it is on, sends
// Wake-on-LAN packets on its network for another computer there that sleeps or is off.

var wakeInfo struct {
	sync.Mutex
	at      time.Time
	targets []protocol.WakeTarget
	ready   bool
}

// wakeTargets is this computer's wake targets and whether it wakes for network access, read at
// most once a minute (pmset is slow).
func wakeTargets() ([]protocol.WakeTarget, bool) {
	wakeInfo.Lock()
	defer wakeInfo.Unlock()
	if time.Since(wakeInfo.at) > time.Minute {
		wakeInfo.targets = wol.Targets()
		wakeInfo.ready = wol.Ready()
		wakeInfo.at = time.Now()
	}
	return wakeInfo.targets, wakeInfo.ready
}

// sendWake is wol.Send: swapped in tests.
var sendWake = wol.Send

func (c *clientConn) wake(req protocol.WakeRequest, reqID string) {
	var res protocol.WakeResult
	if len(req.Targets) == 0 || len(req.Targets) > 8 {
		res.Error = "没有要唤醒的电脑"
	} else {
		log.Printf("wake: %d interface(s), asked by %s", len(req.Targets), c.deviceName)
		n, err := sendWake(req.Targets)
		res.Sent = n
		if err != nil {
			res.Error = err.Error()
		}
	}
	env, _ := protocol.NewEnvelope(protocol.MsgWakeResult, reqID, res)
	_ = c.sendEnvelope(env)
}
