package mobilecore

import (
	"encoding/json"
	"errors"
	"strings"

	"anyremote/internal/protocol"
	"anyremote/internal/wakeup"
)

// Wake wakes a sleeping or shut-down computer (远程唤醒). targetsJSON is its HostInfo.Wake as last
// seen. The phone sends the packets itself (it may be on the same network), and asks a computer
// that is on to send them on its network: the connected one, unless it is the one to wake, else the
// first of relays that answers. relays is other computers' endpoints, each computer's comma-
// separated, computers separated by ";". It returns a wakeup.Report as JSON; an error only when no
// packet went out anywhere.
func (c *Core) Wake(hostID, targetsJSON, relays string) (string, error) {
	var targets []protocol.WakeTarget
	if err := json.Unmarshal([]byte(targetsJSON), &targets); err != nil || len(targets) == 0 {
		return "", errors.New("尚未记录该电脑的唤醒信息，请先成功连接一次")
	}
	var eps []string
	for _, group := range strings.Split(relays, ";") {
		eps = append(eps, splitEndpoints(group)...)
	}
	rep, err := wakeup.Wake(wakeup.Request{
		HostID: hostID, Targets: targets, Connected: c.client(), ConnectedHost: c.host(), Relays: eps, Store: c.store,
	})
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(rep)
	return string(b), nil
}

func splitEndpoints(s string) []string {
	var out []string
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}
