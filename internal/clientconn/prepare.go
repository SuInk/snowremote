package clientconn

import (
	"context"
	"net"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
	"anyremote/internal/devicegroup"
	"anyremote/internal/securechan"
	"anyremote/internal/tailnet"
)

// Prepared owns a TCP connection or an upgraded WebSocket until Connect takes
// it. No SnowRemote Hello, pairing request or session is sent by the race.
type Prepared struct {
	endpoint string
	tcp      net.Conn
	via      bool
	ws       *websocket.Conn
	heard    *heardConn
	sec      *securechan.Channel
	store    *auth.Store
	err      error
}

// Close discards a race result that won't be passed to Connect.
func (p *Prepared) Close() {
	if p == nil {
		return
	}
	p.sec, p.store = nil, nil
	if p.tcp != nil {
		_ = p.tcp.Close()
		p.tcp = nil
	}
	if p.ws != nil {
		_ = p.ws.Close()
		p.ws = nil
	}
}

func (p *Prepared) open(ctx context.Context, store *auth.Store, dialTimeout, tcpTimeout time.Duration) error {
	if p.ws != nil || p.err != nil {
		return p.err
	}
	if target := devicegroup.Target(p.endpoint); target != "" {
		ws, err := devicegroup.Dial(ctx, store, target)
		if err != nil {
			return err
		}
		p.ws = ws
		p.heard = &heardConn{Conn: ws.UnderlyingConn(), wait: clientReadTimeout}
		return nil
	}
	if dialTimeout <= 0 {
		dialTimeout = clientHandshakeTimeout
	}
	// Cancel an upgrade stalled after TCP accept as soon as another path wins.
	// Use the outer context: the TCP dial's context ends before the upgrade.
	var stop func() bool
	dialer := websocket.Dialer{
		NetDialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
			conn := p.tcp
			p.tcp = nil
			if conn == nil {
				wait := dialTimeout
				if tcpTimeout > 0 {
					wait = min(wait, tcpTimeout)
				}
				dctx, cancel := context.WithTimeout(dctx, wait)
				defer cancel()
				var err error
				conn, p.via, err = tailnet.Dial(dctx, network, addr)
				if err != nil {
					return nil, err
				}
			}
			stop = context.AfterFunc(ctx, func() { _ = conn.Close() })
			p.heard = &heardConn{Conn: conn, wait: clientReadTimeout}
			return p.heard, nil
		},
		HandshakeTimeout: dialTimeout,
	}
	_, url := normalizeClientWSURL(p.endpoint)
	ws, _, err := dialer.DialContext(ctx, url, nil)
	if stop != nil {
		stop()
	}
	if err != nil {
		return err
	}
	p.ws = ws
	return nil
}

// verify checks the pinned device before a slow or stale route can displace
// another one. Only Connect sends Hello on the winning channel.
func (p *Prepared) verify(ctx context.Context, store *auth.Store, expected string) error {
	ws := p.ws
	stop := context.AfterFunc(ctx, func() { _ = ws.Close() })
	defer stop()
	_ = ws.SetReadDeadline(time.Now().Add(clientHandshakeTimeout))
	sec, err := securechan.Client(ws, store, expected, clientWriteTimeout)
	if err != nil {
		return err
	}
	p.sec, p.store = sec, store
	return nil
}
