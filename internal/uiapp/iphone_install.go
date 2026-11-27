package uiapp

import (
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// Pairing links: the host shows a QR code of
//
//	anyremote://pair?host=192.168.8.27:7890,100.71.2.3:7890&id=<HostID>&name=<Hostname>&code=7KQXM29F&relay=wss://relay.example.dev
//
// which the iPhone's own Camera recognizes and opens in AnyRemote, so pairing needs no camera
// permission in the app. The gateway token is never in the code: reaching a host through
// /r/<HostID> needs none, only the pairing code, which is one-time and expires.
// The older anyremote://connect?host=…&pin=… form is still accepted.

type pairingLink struct {
	LAN   []string // host:port candidates, tried first
	ID    string
	Name  string
	Code  string
	Relay string // gateway base URL, the fallback when no LAN candidate answers
}

func (l pairingLink) URL() string {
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

func parsePairingLink(raw string) (pairingLink, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "anyremote") {
		return pairingLink{}, false
	}
	q := u.Query()
	var l pairingLink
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
		return pairingLink{}, false
	}
	return l, true
}

// HandleOpenURL handles anyremote:// deep links, as the iPhone Camera opens them from a host's QR code.
func (a *App) HandleOpenURL(rawURL string) {
	l, ok := parsePairingLink(rawURL)
	if !ok {
		return
	}
	a.runUI(func() {
		a.scanSheetOpen = false
		a.page = navDevices
		if l.Relay != "" {
			a.settings.RelayURL = l.Relay
			a.settings.RelayHostID = l.ID
			a.saveSettings()
		}
		a.pinInput = l.Code
		a.connectPairingLink(l)
	})
}

// connectPairingLink connects to the first LAN candidate that answers, else through the gateway.
func (a *App) connectPairingLink(l pairingLink) {
	relayEP := ""
	if l.Relay != "" && l.ID != "" {
		relayEP = clientconn.FormatRelayEndpoint(l.Relay, l.ID)
	}
	if len(l.LAN) == 0 {
		a.selectedHostID = relayEP
		a.connectToEndpoint(relayEP, l.Code)
		return
	}
	a.connecting = true
	a.errorBanner = ""
	go func() {
		winner := make(chan string, len(l.LAN))
		for _, ep := range l.LAN {
			go func(ep string) {
				conn, err := net.DialTimeout("tcp", ep, 1500*time.Millisecond)
				if err != nil {
					winner <- ""
					return
				}
				_ = conn.Close()
				winner <- ep
			}(ep)
		}
		chosen := ""
		for range l.LAN {
			if ep := <-winner; ep != "" {
				chosen = ep
				break
			}
		}
		if chosen == "" {
			chosen = relayEP
		}
		if chosen == "" {
			chosen = l.LAN[0]
		}
		a.runUI(func() {
			a.endpointInput = chosen
			a.selectedHostID = chosen
			a.connectToEndpoint(chosen, l.Code)
		})
	}()
}

// localPairingLink describes this Mac's embedded host for the QR code it shows.
func (a *App) localPairingLink() (pairingLink, bool) {
	if a.localHost == nil {
		return pairingLink{}, false
	}
	info := a.localHost.HostInfo()
	l := pairingLink{ID: info.HostID, Name: info.Hostname, Code: a.localHost.PIN()}
	for _, ip := range info.Addresses {
		if ip == "" || strings.HasPrefix(ip, "127.") || strings.Contains(ip, ":") {
			continue
		}
		l.LAN = append(l.LAN, fmt.Sprintf("%s:%d", ip, protocol.DefaultPort))
	}
	// Same-network addresses first: they answer fastest, and the phone tries them in order.
	sort.SliceStable(l.LAN, func(i, j int) bool { return !isTailscaleEndpoint(l.LAN[i]) && isTailscaleEndpoint(l.LAN[j]) })
	if online, relayURL, _ := a.localHost.RelayStatus(); online && relayURL != "" {
		l.Relay = relayURL
	}
	return l, len(l.LAN) > 0 || l.Relay != ""
}

// pairingQRBitmap returns the QR code of text, made once per text.
func (a *App) pairingQRBitmap(text string) *ui.Bitmap {
	if text == "" {
		return nil
	}
	if a.qrBitmapURL == text && a.qrBitmap != nil {
		return a.qrBitmap
	}
	q, err := qrcode.New(text, qrcode.Medium)
	if err != nil {
		return nil
	}
	q.DisableBorder = true
	png, err := q.PNG(-8) // 8 pixels per module: crisp when shown at about 200 DIPs
	if err != nil {
		return nil
	}
	bmp, err := ui.DecodeBitmap(png)
	if err != nil {
		return nil
	}
	a.qrBitmap, a.qrBitmapURL = bmp, text
	return bmp
}

// isTailscaleEndpoint reports whether host:port is in Tailscale's CGNAT range, 100.64.0.0/10.
func isTailscaleEndpoint(ep string) bool {
	h, _, err := net.SplitHostPort(ep)
	if err != nil {
		h = ep
	}
	ip := net.ParseIP(h).To4()
	return ip != nil && ip[0] == 100 && ip[1]&0xC0 == 64
}
