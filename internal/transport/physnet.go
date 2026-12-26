package transport

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
)

// physNet is the network ICE works with. Its sockets stay on the interface their address belongs to,
// whatever routes a VPN or proxy app takes. Some of these apps have iOS let nothing around them: all
// that is sent from the Wi-Fi's address fails with "can't assign requested address", even to a
// computer beside it. Then the sockets have no address of their own and go through the app, which
// hands what is for the local network on to it.
type physNet struct {
	*stdnet.Net
	mu     sync.Mutex
	routes map[netip.Addr]physRoute // by our own address, looked at a moment ago: many sockets are opened at once
}

type physRoute struct {
	index  int  // of the interface
	tunnel bool // tunnelOnly
	at     time.Time
}

func (n *physNet) route(ip net.IP) physRoute {
	a, _ := netip.AddrFromSlice(ip)
	n.mu.Lock()
	defer n.mu.Unlock()
	r, ok := n.routes[a]
	if !ok || time.Since(r.at) > 2*time.Second {
		r = physRoute{interfaceOf(ip), ip.To4() != nil && tunnelOnly(ip), time.Now()}
		if n.routes == nil {
			n.routes = map[netip.Addr]physRoute{}
		}
		n.routes[a] = r
	}
	return r
}

func newPhysNet() (*physNet, error) {
	n, err := stdnet.NewNet()
	if err != nil {
		return nil, err
	}
	return &physNet{Net: n}, nil
}

// Interfaces are those of now: stdnet keeps the ones it saw first, and this one lasts as long as the
// app while the phone goes from network to network.
func (n *physNet) Interfaces() ([]*transport.Interface, error) {
	now, err := stdnet.NewNet()
	if err != nil {
		return nil, err
	}
	return now.Interfaces()
}

func (n *physNet) ListenUDP(network string, laddr *net.UDPAddr) (transport.UDPConn, error) {
	if laddr == nil || laddr.IP == nil || laddr.IP.IsUnspecified() || laddr.IP.IsLoopback() {
		return n.Net.ListenUDP(network, laddr)
	}
	r := n.route(laddr.IP)
	if r.tunnel {
		return n.Net.ListenUDP(network, &net.UDPAddr{Port: laddr.Port})
	}
	lc := net.ListenConfig{Control: stayOn(r.index)}
	pc, err := lc.ListenPacket(context.Background(), network, laddr.String())
	if err != nil {
		return nil, err
	}
	return pc.(*net.UDPConn), nil
}

// ResolveUDPAddr looks past a proxy app that answers every name with an address of its own
// (198.18.0.0/15), which leads nowhere from a socket that goes around it.
func (n *physNet) ResolveUDPAddr(network, address string) (*net.UDPAddr, error) {
	a, err := n.Net.ResolveUDPAddr(network, address)
	if err != nil || a == nil {
		return a, err
	}
	if ip, ok := netip.AddrFromSlice(a.IP); !ok || !proxyPrefix.Contains(ip.Unmap()) {
		return a, nil
	}
	host, _, err := net.SplitHostPort(address)
	ips := physicalIPv4()
	if err != nil || len(ips) == 0 || tunnelOnly(ips[0]) { // its address is right for what goes through it
		return a, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	kind := "ip4"
	if strings.HasSuffix(network, "6") {
		kind = "ip6"
	}
	found, err := physResolver.LookupIP(ctx, kind, host)
	if err != nil {
		return nil, err
	}
	return &net.UDPAddr{IP: found[0], Port: a.Port}, nil
}

// Public servers, as the phone's own is the proxy app now. Only the names of STUN servers go there.
var publicDNS = []string{"223.5.5.5:53", "1.1.1.1:53"}

var physResolver = &net.Resolver{
	PreferGo: true,
	Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var err error
		for _, ip := range physicalIPv4() {
			d := net.Dialer{LocalAddr: &net.UDPAddr{IP: ip}, Control: stayOn(interfaceOf(ip))}
			for _, server := range publicDNS {
				var c net.Conn
				if c, err = d.DialContext(ctx, "udp4", server); err == nil {
					return c, nil
				}
			}
		}
		if err == nil {
			err = &net.DNSError{Err: "no network besides a tunnel"}
		}
		return nil, err
	},
}

// tunnelOnly says whether the system lets nothing out from this address but through a tunnel: a socket
// held to its interface is given another address. Connecting one sends nothing. Where sockets can't be held
// to an interface this tells nothing, and one with an address of its own is right as before.
func tunnelOnly(ip net.IP) bool {
	if !bindsInterface {
		return false
	}
	d := net.Dialer{Control: stayOn(interfaceOf(ip))}
	c, err := d.Dial("udp4", publicDNS[0])
	if err != nil {
		return false
	}
	defer c.Close()
	own := c.LocalAddr().(*net.UDPAddr).IP
	return !own.Equal(ip) && !isPhysicalICEInterface(nameOf(own))
}

func nameOf(ip net.IP) (name string) {
	each(func(i net.Interface, has net.IP) bool {
		if has.Equal(ip) {
			name = i.Name
		}
		return name != ""
	})
	return name
}

func physicalIPv4() (ips []net.IP) {
	each(func(i net.Interface, ip net.IP) bool {
		if ip.To4() != nil && !ip.IsLoopback() && isPhysicalICEInterface(i.Name) && isLocalICEIP(ip) {
			ips = append(ips, ip)
		}
		return false
	})
	return ips
}

// interfaceOf is the index of the interface with this address; 0: none.
func interfaceOf(ip net.IP) (index int) {
	each(func(i net.Interface, has net.IP) bool {
		if has.Equal(ip) {
			index = i.Index
		}
		return index != 0
	})
	return index
}

func each(f func(net.Interface, net.IP) (stop bool)) {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && f(i, n.IP) {
				return
			}
		}
	}
}

// stayOn has a socket send through the interface with this index, whatever the routes say. Where that
// can't be had, it goes as the system likes, as before.
func stayOn(index int) func(network, address string, c syscall.RawConn) error {
	if index == 0 {
		return nil
	}
	return func(network, _ string, c syscall.RawConn) error {
		return c.Control(func(fd uintptr) { bindInterface(fd, index, strings.HasSuffix(network, "6")) })
	}
}
