package mobilecore

import (
	"anyremote/internal/account"
	"anyremote/internal/devicegroup"
	"encoding/json"
	"runtime"
)

const EventDeviceGroup = "device_group"

func accountPlatform() string {
	if runtime.GOOS == "darwin" {
		return "ios"
	}
	return runtime.GOOS
}
func marshal(v any) (string, error) { b, err := json.Marshal(v); return string(b), err }
func (c *Core) ReportActivity(service, version string) {
	account.ReportActivity(c.store.Dir(), service, accountPlatform(), version, false)
}

func (c *Core) initGroup() {
	c.group = devicegroup.New(c.store, accountPlatform())
	c.group.Changed = c.groupChanged
}
func (c *Core) groupChanged(s devicegroup.State, removed []string) {
	keys := map[string]string{}
	for _, d := range s.Devices {
		if !d.Self {
			keys[d.ID] = d.Key
		}
	}
	c.store.SetGroupHosts(keys)
	c.mu.Lock()
	sc := c.scanner
	c.mu.Unlock()
	if sc != nil {
		sc.SetGroup(s)
	}
	for _, id := range removed {
		c.sessions.Disconnect(id)
		if c.ConnectedHostID() == id {
			c.Disconnect()
		}
	}
	c.emit(EventDeviceGroup, s)
}
func (c *Core) GroupCommand(op, value string) { c.group.Command(op, value) }
func (c *Core) GroupJSON() string             { raw, _ := marshal(c.group.State()); return raw }
