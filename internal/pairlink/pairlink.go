// Package pairlink reads and writes the pairing links a host shows as a QR code:
//
//	anyremote://pair?host=192.168.8.27:7890,100.71.2.3:7890&id=<HostID>&name=<Hostname>&code=7KQXM29F&relay=wss://relay.example.dev
//
// The older anyremote://connect?host=…&pin=… form is still accepted.
package pairlink

import (
	"net/url"
	"strings"

	"anyremote/internal/auth"
)

// Link is a host's pairing link.
type Link struct {
	LAN   []string // host:port candidates, tried first
	ID    string
	Name  string
	Code  string
	Relay string // gateway base URL, the fallback when no LAN candidate answers
}

func (l Link) URL() string {
	q := url.Values{}
	if len(l.LAN) > 0 {
		q.Set("host", strings.Join(l.LAN, ","))
	}
	if l.ID != "" {
		q.Set("id", l.ID)
	}
	if l.Name != "" {
		q.Set("name", l.Name)
	}
	if l.Code != "" {
		q.Set("code", auth.NormalizePairingCode(l.Code))
	}
	if l.Relay != "" {
		q.Set("relay", l.Relay)
	}
	return "anyremote://pair?" + q.Encode()
}

func Parse(raw string) (Link, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "anyremote") {
		return Link{}, false
	}
	q := u.Query()
	var l Link
	hosts := q.Get("host")
	if hosts == "" && u.Host != "" && !strings.EqualFold(u.Host, "connect") && !strings.EqualFold(u.Host, "pair") {
		hosts = u.Host
	}
	for _, h := range strings.Split(hosts, ",") {
		if h = strings.TrimSpace(h); h != "" {
			l.LAN = append(l.LAN, h)
		}
	}
	l.ID = strings.TrimSpace(q.Get("id"))
	l.Name = strings.TrimSpace(q.Get("name"))
	l.Code = strings.TrimSpace(q.Get("code"))
	if l.Code == "" {
		l.Code = strings.TrimSpace(q.Get("pin"))
	}
	l.Relay = strings.TrimSpace(q.Get("relay"))
	if len(l.LAN) == 0 && (l.Relay == "" || l.ID == "") {
		return Link{}, false
	}
	return l, true
}
