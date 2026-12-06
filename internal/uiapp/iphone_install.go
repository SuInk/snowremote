package uiapp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	qrcode "github.com/skip2/go-qrcode"

	"anyremote/internal/clientconn"
	"anyremote/internal/pairlink"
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

// pairingLink is the shared pairing link (package pairlink).
type pairingLink = pairlink.Link

func parsePairingLink(raw string) (pairingLink, bool) { return pairlink.Parse(raw) }

// HandleOpenURL handles anyremote:// deep links, as the iPhone Camera opens them from a host's QR code.
func (a *App) HandleOpenURL(rawURL string) {
	if p := oauthCallback(rawURL); p != "" {
		a.runUI(func() { a.finishCodeFlow(p, rawURL) })
		return
	}
	if isEmailLink(rawURL) {
		a.runUI(a.openEmailSignIn)
		return
	}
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

// startQRScan opens the app's own QR scanner (QRScanPlugin, on iOS) and pairs with the computer
// whose code it reads. Without the scanner it explains how to scan with the system camera instead.
func (a *App) startQRScan() {
	if a.scanning {
		return
	}
	a.scanning = true
	go func() {
		var r struct {
			Text string `json:"text"`
		}
		err := mygo.Native("qrscan").Call(context.Background(), "scan", nil, &r)
		a.runUI(func() {
			a.scanning = false
			var ne *mygo.NativeError
			switch {
			case err == nil:
				if _, ok := parsePairingLink(r.Text); !ok {
					a.pendingToast = tr("这不是 AnyRemote 的配对二维码")
					return
				}
				a.HandleOpenURL(r.Text)
			case errors.As(err, &ne) && ne.Code == "Cancelled":
			case errors.As(err, &ne) && ne.Code == "Denied":
				a.pendingToast = tr("相机权限已关闭，请到「设置 › AnyRemote」里打开")
			default:
				a.scanSheetOpen = true // no scanner here: the system camera works too
			}
		})
	}()
}
