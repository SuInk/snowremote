// Package wakeup wakes a sleeping or shut-down computer (远程唤醒) from any device: with Wake-on-LAN
// packets of its own, and through another computer that is on, which sends them on its network.
package wakeup

import (
	"errors"
	"sync"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
	"anyremote/internal/wol"
)

// Report says how a wake went: packets this device sent on its own network, and those another
// computer sent on its network (Via names it).
type Report struct {
	Local   int    `json:"local"`
	Relayed int    `json:"relayed"`
	Via     string `json:"via,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Request is what to wake and who can help.
type Request struct {
	HostID  string
	Targets []protocol.WakeTarget // its HostInfo.Wake as last seen
	// Connected is the open connection, if any, and ConnectedHost the computer it is to.
	Connected     *clientconn.Client
	ConnectedHost protocol.HostInfo
	// Relays are other computers' addresses, for when the connected one can't help; the first of them
	// to answer does.
	Relays []string
	Store  *auth.Store
}

// Wake sends the packets. It fails only when none went out anywhere.
func Wake(r Request) (Report, error) {
	var rep Report
	if len(r.Targets) == 0 {
		return rep, errors.New("尚未记录该电脑的唤醒信息，请先成功连接一次")
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		rep.Local, _ = wol.Send(r.Targets)
	}()

	var relayErr error
	relayed, via := 0, ""
	if r.Connected != nil && r.ConnectedHost.HostID != r.HostID {
		n, err := r.Connected.Wake(r.Targets)
		if err == nil {
			relayed, via = n, r.ConnectedHost.Hostname
		}
		relayErr = err
	}
	if eps := clientconn.DedupeEndpoints(r.Relays); relayed == 0 && len(eps) > 0 {
		n, name, err := wakeVia(r.Store, eps, r.HostID, r.Targets)
		if err == nil && n > 0 {
			relayed, via = n, name
		} else {
			relayErr = err
		}
	}
	wg.Wait()
	rep.Relayed, rep.Via = relayed, via
	if rep.Local == 0 && rep.Relayed == 0 {
		if relayErr == nil {
			relayErr = errors.New("未找到可转发唤醒指令的在线电脑")
		}
		return rep, relayErr
	}
	if relayErr != nil && rep.Relayed == 0 {
		rep.Error = relayErr.Error()
	}
	return rep, nil
}

// wakeVia connects for a moment to another computer at one of eps (the first to answer) and has it
// send the packets on its network.
func wakeVia(store *auth.Store, eps []string, wakeHostID string, targets []protocol.WakeTarget) (int, string, error) {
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
				Store:       store,
				ForceTCP:    true,
				DialTimeout: 4 * time.Second,
			})
			if err == nil && snap.Host.HostID == wakeHostID {
				_ = cli.Close() // the one to wake: it can't wake itself
				cli, err = nil, errors.New("目标电脑无法唤醒自身")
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
			return 0, "", errors.New("转发唤醒指令的在线电脑无响应")
		}
	}
	return 0, "", lastErr
}
