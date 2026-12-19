package mobilecore

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
	"anyremote/internal/wol"
)

// WakeReport says how a wake went: packets this phone sent on its own network, and those another
// computer sent on its network (Via names it).
type WakeReport struct {
	Local   int    `json:"local"`
	Relayed int    `json:"relayed"`
	Via     string `json:"via,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Wake wakes a sleeping or shut-down computer (远程唤醒). targetsJSON is its HostInfo.Wake as last
// seen. The phone sends the packets itself (it may be on the same network), and asks a computer
// that is on to send them on its network: the connected one, unless it is the one to wake, else the
// first of relays that answers. relays is other computers' endpoints, each computer's comma-
// separated, computers separated by ";". It returns a WakeReport as JSON; an error only when no
// packet went out anywhere.
func (c *Core) Wake(hostID, targetsJSON, relays string) (string, error) {
	var targets []protocol.WakeTarget
	if err := json.Unmarshal([]byte(targetsJSON), &targets); err != nil || len(targets) == 0 {
		return "", errors.New("还不知道怎么唤醒这台电脑：先连上它一次")
	}
	var rep WakeReport
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		rep.Local, _ = wol.Send(targets)
	}()

	var relayErr error
	if cli := c.client(); cli != nil && c.host().HostID != hostID {
		n, err := cli.Wake(targets)
		if err == nil {
			rep.Relayed, rep.Via = n, c.host().Hostname
		}
		relayErr = err
	}
	if rep.Relayed == 0 {
		var allEps []string
		for _, group := range strings.Split(relays, ";") {
			allEps = append(allEps, splitEndpoints(group)...)
		}
		allEps = clientconn.DedupeEndpoints(allEps)
		if len(allEps) > 0 {
			n, name, err := c.wakeVia(allEps, hostID, targets)
			if err == nil && n > 0 {
				rep.Relayed, rep.Via = n, name
			} else {
				relayErr = err
			}
		}
	}
	wg.Wait()
	if rep.Local == 0 && rep.Relayed == 0 {
		if relayErr == nil {
			relayErr = errors.New("没有能帮忙唤醒的电脑")
		}
		return "", relayErr
	}
	if relayErr != nil && rep.Relayed == 0 {
		rep.Error = relayErr.Error()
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

// wakeVia connects for a moment to another computer at one of eps (the first to answer) and has it
// send the packets on its network.
func (c *Core) wakeVia(eps []string, wakeHostID string, targets []protocol.WakeTarget) (int, string, error) {
	type got struct {
		cli  *clientconn.Client
		name string
		err  error
	}
	ch := make(chan got, len(eps))
	for _, ep := range eps {
		go func(ep string) {
			cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
				Endpoint:    ep,
				Store:       c.store,
				ForceTCP:    true,
				DialTimeout: 4 * time.Second,
			})
			if err == nil && snap.Host.HostID == wakeHostID {
				_ = cli.Close() // the one to wake: it can't wake itself
				cli, err = nil, errors.New("要唤醒的电脑自己不能帮忙")
			}
			ch <- got{cli, snap.Host.Hostname, err}
		}(ep)
	}
	var lastErr error
	deadline := time.After(12 * time.Second)
	for i := 0; i < len(eps); i++ {
		select {
		case g := <-ch:
			if g.err != nil {
				lastErr = g.err
				continue
			}
			// The others may still connect: close them when they do.
			go func(left int) {
				for j := 0; j < left; j++ {
					if o := <-ch; o.cli != nil {
						_ = o.cli.Close()
					}
				}
			}(len(eps) - i - 1)
			n, err := g.cli.Wake(targets)
			_ = g.cli.Close()
			return n, g.name, err
		case <-deadline:
			return 0, "", errors.New("帮忙的电脑没有回应")
		}
	}
	return 0, "", lastErr
}
