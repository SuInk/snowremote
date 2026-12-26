package natmap

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tailscale.com/net/netns"
)

// fakeRouter is a router at 127.0.0.1 that opens ports by NAT-PMP (RFC 6886) or UPnP.
type fakeRouter struct {
	public    netip.Addr
	permanent bool // UPnP: opens ports for good only

	mu    sync.Mutex
	open  map[uint16]uint16 // public port to ours
	asked []string          // everything it was asked to open or close
}

func (r *fakeRouter) did(open bool, proto string, public, ours uint16) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if open {
		r.open[public] = ours
	} else {
		delete(r.open, public)
	}
	r.asked = append(r.asked, fmt.Sprintf("%v %s %d", open, proto, ours))
}

func (r *fakeRouter) ports() (n int, asked []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.open), slices.Clone(r.asked)
}

func listen(t *testing.T, addr string) net.PacketConn {
	pc, err := net.ListenPacket("udp4", addr)
	if err != nil {
		t.Skipf("another program has %s: %v", addr, err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	return pc
}

func atLoopback(t *testing.T) {
	netns.SetEnabled(false)
	was := gateway
	lo := netip.MustParseAddr("127.0.0.1")
	gateway = func() (gw, self netip.Addr, ok bool) { return lo, lo, true }
	t.Cleanup(func() { Wait(7 * time.Second); gateway = was; netns.SetEnabled(true) })
}

func pmpRouter(t *testing.T, public string) *fakeRouter {
	atLoopback(t)
	r := &fakeRouter{public: netip.MustParseAddr(public), open: map[uint16]uint16{}}
	pc := listen(t, "127.0.0.1:5351")
	go func() {
		b := make([]byte, 1500)
		for {
			n, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			if n < 2 || b[0] != 0 { // version 0: NAT-PMP
				continue
			}
			ans := make([]byte, 8, 16)
			ans[1] = 0x80 | b[1]
			switch {
			case b[1] == 0:
				ip := r.public.As4()
				ans = append(ans, ip[:]...)
			case n >= 12:
				ours, life := binary.BigEndian.Uint16(b[4:]), binary.BigEndian.Uint32(b[8:])
				proto := map[byte]string{1: "udp", 2: "tcp"}[b[1]]
				r.did(life > 0, proto, ours+1, ours)
				ans = binary.BigEndian.AppendUint16(ans, ours)
				ans = binary.BigEndian.AppendUint16(ans, ours+1)
				ans = binary.BigEndian.AppendUint32(ans, life)
			}
			_, _ = pc.WriteTo(ans, from)
		}
	}()
	return r
}

const upnpDevice = `<?xml version="1.0"?><root xmlns="urn:schemas-upnp-org:device-1-0"><specVersion><major>1</major><minor>0</minor></specVersion><device>
<deviceType>urn:schemas-upnp-org:device:InternetGatewayDevice:1</deviceType><friendlyName>r</friendlyName><manufacturer>r</manufacturer><modelName>r</modelName><UDN>uuid:1</UDN>
<deviceList><device><deviceType>urn:schemas-upnp-org:device:WANDevice:1</deviceType><UDN>uuid:2</UDN><deviceList><device><deviceType>urn:schemas-upnp-org:device:WANConnectionDevice:1</deviceType><UDN>uuid:3</UDN>
<serviceList><service><serviceType>urn:schemas-upnp-org:service:WANIPConnection:1</serviceType><serviceId>urn:upnp-org:serviceId:WANIPConn1</serviceId><SCPDURL>/s.xml</SCPDURL><controlURL>/ctl</controlURL><eventSubURL>/e</eventSubURL></service></serviceList>
</device></deviceList></device></deviceList></device></root>`

func upnpRouter(t *testing.T, public string, permanent bool) *fakeRouter {
	atLoopback(t)
	r := &fakeRouter{public: netip.MustParseAddr(public), permanent: permanent, open: map[uint16]uint16{}}
	field := func(body, name string) string {
		if m := regexp.MustCompile("<" + name + `[^>]*>([^<]*)<`).FindStringSubmatch(body); m != nil {
			return m[1]
		}
		return ""
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/d.xml", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, upnpDevice) })
	mux.HandleFunc("/ctl", func(w http.ResponseWriter, q *http.Request) {
		raw, _ := io.ReadAll(q.Body)
		body, action := string(raw), strings.Trim(q.Header.Get("SOAPAction"), `"`)
		action = action[strings.LastIndex(action, "#")+1:]
		var public, ours uint16
		_, _ = fmt.Sscan(field(body, "NewExternalPort"), &public)
		_, _ = fmt.Sscan(field(body, "NewInternalPort"), &ours)
		out := ""
		switch action {
		case "GetExternalIPAddress":
			out = "<NewExternalIPAddress>" + r.public.String() + "</NewExternalIPAddress>"
		case "GetStatusInfo":
			out = "<NewConnectionStatus>Connected</NewConnectionStatus><NewLastConnectionError>ERROR_NONE</NewLastConnectionError><NewUptime>9</NewUptime>"
		case "AddPortMapping":
			if r.permanent && field(body, "NewLeaseDuration") != "0" {
				w.WriteHeader(500)
				_, _ = io.WriteString(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><s:Fault><faultcode>s:Client</faultcode><faultstring>UPnPError</faultstring><detail><UPnPError xmlns="urn:schemas-upnp-org:control-1-0"><errorCode>725</errorCode><errorDescription>OnlyPermanentLeasesSupported</errorDescription></UPnPError></detail></s:Fault></s:Body></s:Envelope>`)
				return
			}
			r.did(true, strings.ToLower(field(body, "NewProtocol")), public, ours)
		case "DeletePortMapping":
			r.did(false, strings.ToLower(field(body, "NewProtocol")), public, 0)
		default:
			w.WriteHeader(500)
			return
		}
		fmt.Fprintf(w, `<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:%sResponse xmlns:u="urn:schemas-upnp-org:service:WANIPConnection:1">%s</u:%sResponse></s:Body></s:Envelope>`, action, out, action)
	})
	hs := httptest.NewServer(mux)
	t.Cleanup(hs.Close)
	pc := listen(t, "127.0.0.1:1900")
	go func() {
		b := make([]byte, 1500)
		for {
			_, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			_, _ = pc.WriteTo([]byte("HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=100\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\nUSN: uuid:1::urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\nEXT:\r\nSERVER: test\r\nLOCATION: "+hs.URL+"/d.xml\r\n\r\n"), from)
		}
	}()
	return r
}

func socket(t *testing.T) netip.AddrPort {
	return listen(t, "127.0.0.1:0").LocalAddr().(*net.UDPAddr).AddrPort()
}

func await(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("timed out: " + what)
		}
	}
}

func TestOpensOneUDPPortAndGivesItBack(t *testing.T) {
	for name, router := range map[string]func(*testing.T) *fakeRouter{
		"pmp":  func(t *testing.T) *fakeRouter { return pmpRouter(t, "203.0.114.5") },
		"upnp": func(t *testing.T) *fakeRouter { return upnpRouter(t, "203.0.114.5", false) },
	} {
		t.Run(name, func(t *testing.T) {
			r, local := router(t), socket(t)
			got := make(chan netip.AddrPort, 4)
			m := Open(local, func(a netip.AddrPort) { got <- a })
			var a netip.AddrPort
			select {
			case a = <-got:
			case <-time.After(8 * time.Second):
				t.Fatalf("no port: %q", m.State())
			}
			n, asked := r.ports()
			if a.Addr() != r.public || r.open[a.Port()] != local.Port() || m.State() != name || n != 1 {
				t.Errorf("%v as %s, open %v", a, m.State(), r.open)
			}
			for _, q := range asked {
				if q != fmt.Sprintf("true udp %d", local.Port()) {
					t.Errorf("asked the router for %q", q)
				}
			}
			m.Close()
			Wait(7 * time.Second)
			await(t, "the port to be closed", func() bool { n, _ := r.ports(); return n == 0 })
		})
	}
}

// A port that would be of no use, or would stay for good, is given back and nobody hears of it.
func TestUselessPortsAreGivenBack(t *testing.T) {
	for name, c := range map[string]struct {
		router func(*testing.T) *fakeRouter
		want   string
	}{
		"behind a carrier": {func(t *testing.T) *fakeRouter { return pmpRouter(t, "10.29.144.20") }, "double-nat"},
		"for good":         {func(t *testing.T) *fakeRouter { return upnpRouter(t, "203.0.114.5", true) }, "none"},
	} {
		t.Run(name, func(t *testing.T) {
			r := c.router(t)
			m := Open(socket(t), func(a netip.AddrPort) { t.Errorf("told of a port") })
			await(t, "a verdict", func() bool { return m.State() != "" })
			Wait(7 * time.Second)
			await(t, "the port to be closed", func() bool { n, asked := r.ports(); return n == 0 && len(asked) >= 2 })
			if m.State() != c.want {
				t.Errorf("%q, want %q", m.State(), c.want)
			}
		})
	}
}

// Closed while the router is still at it, the port is given back all the same.
func TestClosedTooSoon(t *testing.T) {
	r := upnpRouter(t, "203.0.114.5", false)
	m := Open(socket(t), func(netip.AddrPort) {})
	await(t, "the router to be asked", func() bool { _, asked := r.ports(); return len(asked) > 0 })
	m.Close()
	Wait(7 * time.Second)
	if n, _ := r.ports(); n != 0 {
		t.Error("the port is still open")
	}
}

func TestNoRouterOfOurs(t *testing.T) {
	atLoopback(t)
	m := Open(netip.MustParseAddrPort("192.168.9.9:4000"), func(netip.AddrPort) { t.Error("told of a port") })
	await(t, "a verdict", func() bool { return m.State() == "none" })
}

func TestPublic(t *testing.T) {
	for ip, want := range map[string]bool{"8.8.8.8": true, "10.1.1.1": false, "192.168.1.1": false, "100.64.3.3": false, "198.18.0.1": false, "0.0.0.0": false, "127.0.0.1": false, "2408::1": false} {
		if public(netip.MustParseAddr(ip)) != want {
			t.Errorf("%s: want %v", ip, want)
		}
	}
}

// With the router of the network this runs on (ANYREMOTE_REAL_ROUTER=1): what comes of asking it.
func TestTheRealRouter(t *testing.T) {
	if os.Getenv("ANYREMOTE_REAL_ROUTER") == "" {
		t.Skip("set ANYREMOTE_REAL_ROUTER=1 to ask the real router for a port")
	}
	_, self, ok := gateway()
	if !ok {
		t.Fatal("no router")
	}
	pc := listen(t, netip.AddrPortFrom(self, 0).String())
	start := time.Now()
	m := Open(pc.LocalAddr().(*net.UDPAddr).AddrPort(), func(netip.AddrPort) {})
	await(t, "a verdict", func() bool { return m.State() != "" })
	t.Logf("%s after %v", m.State(), time.Since(start).Round(time.Millisecond))
	m.Close()
	Wait(7 * time.Second)
}
