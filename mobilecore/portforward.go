package mobilecore

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"sync"
	"time"

	"anyremote/internal/clientconn"
)

// Port forwarding, after tailcat's `forward`: a port on this phone's loopback whose connections come
// out at a port on the computer's (a dev server at localhost:3000 opens in the phone's browser at
// 127.0.0.1:<local>). Each forward belongs to the computer it was made for and outlives reconnects
// to it; a connection while the phone is connected to another computer is refused, never carried
// to the wrong one.
//
// The port listens on 127.0.0.1 only, never on the phone's network. Other code on the phone can still
// reach it (as with ssh -L), so the app closes every forward when it goes to the background, and
// the local port is random, not the computer's.

// waitForConnection is how long a new forwarded connection waits for the computer during a reconnect.
const waitForConnection = 10 * time.Second

// Forward is one forwarded port, as ForwardsJSON lists it.
type Forward struct {
	HostID      string `json:"host_id"`
	HostName    string `json:"host_name"`
	RemotePort  int    `json:"remote_port"`
	LocalPort   int    `json:"local_port"`
	Connections int    `json:"connections"` // open right now
	LastError   string `json:"last_error,omitempty"`
}

type forward struct {
	Forward
	ln net.Listener
}

type forwards struct {
	mu   sync.Mutex
	list map[int]*forward // by local port
}

// ForwardResult is ForwardPort's answer.
type ForwardResult struct {
	LocalPort int    `json:"local_port,omitempty"`
	URL       string `json:"url,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ForwardPort makes a port on this phone's loopback that carries to remotePort on the connected
// computer: a ForwardResult, as JSON, with the local port and its http:// address, or why not.
func (c *Core) ForwardPort(remotePort int) string {
	r := ForwardResult{}
	local, err := c.forwardPort(remotePort)
	if err != nil {
		r.Error = err.Error()
	} else {
		r.LocalPort, r.URL = local, ForwardURL(local)
	}
	b, _ := json.Marshal(r)
	return string(b)
}

func (c *Core) forwardPort(remotePort int) (int, error) {
	if remotePort < 1 || remotePort > 65535 {
		return 0, fmt.Errorf("端口号 %d 无效", remotePort)
	}
	c.mu.Lock()
	host := c.state.Host
	connected := c.state.Phase == PhaseConnected && c.cli != nil
	c.mu.Unlock()
	if !connected || host.HostID == "" {
		return 0, errors.New("请先连接电脑")
	}

	c.fwd.mu.Lock()
	defer c.fwd.mu.Unlock()
	for _, f := range c.fwd.list {
		if f.HostID == host.HostID && f.RemotePort == remotePort {
			return f.LocalPort, nil
		}
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	f := &forward{
		Forward: Forward{
			HostID:     host.HostID,
			HostName:   host.Hostname,
			RemotePort: remotePort,
			LocalPort:  ln.Addr().(*net.TCPAddr).Port,
		},
		ln: ln,
	}
	if c.fwd.list == nil {
		c.fwd.list = make(map[int]*forward)
	}
	c.fwd.list[f.LocalPort] = f
	go c.acceptForward(f)
	return f.LocalPort, nil
}

// StopForward closes a forwarded port and the connections through it.
func (c *Core) StopForward(localPort int) {
	c.fwd.mu.Lock()
	f := c.fwd.list[localPort]
	delete(c.fwd.list, localPort)
	c.fwd.mu.Unlock()
	if f != nil {
		_ = f.ln.Close()
	}
}

// StopAllForwards closes every forwarded port. The app calls it on going to the background: a
// listening port on the phone's loopback is reachable by anything else on the phone (another app,
// a web page in Safari), so it stays open only while the app is in front and using it.
func (c *Core) StopAllForwards() {
	c.fwd.mu.Lock()
	all := c.fwd.list
	c.fwd.list = nil
	c.fwd.mu.Unlock()
	for _, f := range all {
		_ = f.ln.Close()
	}
}

// ForwardsJSON lists the forwarded ports, []Forward ordered by computer and port.
func (c *Core) ForwardsJSON() string {
	c.fwd.mu.Lock()
	out := make([]Forward, 0, len(c.fwd.list))
	for _, f := range c.fwd.list {
		out = append(out, f.Forward)
	}
	c.fwd.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].HostID != out[j].HostID {
			return out[i].HostName < out[j].HostName
		}
		return out[i].RemotePort < out[j].RemotePort
	})
	b, _ := json.Marshal(out)
	return string(b)
}

// ForwardURL is the address on this phone for a forwarded port, http://127.0.0.1:<port>.
func ForwardURL(localPort int) string {
	return "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort))
}

func (c *Core) acceptForward(f *forward) {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return // stopped
		}
		go c.carry(f, conn)
	}
}

// carry takes one connection to the computer the forward belongs to, waiting out a reconnect.
func (c *Core) carry(f *forward, conn net.Conn) {
	cli, err := c.clientFor(f.HostID)
	if err == nil {
		c.noteForward(f, 1, "")
		ended, err := cli.OpenPort(conn, f.RemotePort)
		if err != nil {
			c.noteForward(f, -1, err.Error())
			return
		}
		<-ended
		c.noteForward(f, -1, "")
		return
	}
	_ = conn.Close()
	c.noteForward(f, 0, err.Error())
}

// clientFor is the connection to hostID, waiting a little while one is being made.
func (c *Core) clientFor(hostID string) (*clientconn.Client, error) {
	deadline := time.Now().Add(waitForConnection)
	for {
		c.mu.Lock()
		cli, st := c.cli, c.state
		c.mu.Unlock()
		if cli != nil && st.Phase == PhaseConnected {
			if st.Host.HostID != hostID {
				return nil, errors.New("当前已连接到另一台电脑")
			}
			return cli, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("未连接到电脑")
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func (c *Core) noteForward(f *forward, d int, why string) {
	c.fwd.mu.Lock()
	f.Connections = max(f.Connections+d, 0)
	if why != "" {
		f.LastError = why
	} else if d > 0 {
		f.LastError = ""
	}
	c.fwd.mu.Unlock()
}
