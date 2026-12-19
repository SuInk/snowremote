// Package wol sends Wake-on-LAN magic packets and finds this computer's own wake targets.
package wol

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"anyremote/internal/protocol"
)

// MagicPacket is 6 × 0xFF followed by the MAC 16 times.
func MagicPacket(mac string) ([]byte, error) {
	hw, err := net.ParseMAC(mac)
	if err != nil || len(hw) != 6 {
		return nil, fmt.Errorf("不是网卡地址: %q", mac)
	}
	p := make([]byte, 0, 102)
	for i := 0; i < 6; i++ {
		p = append(p, 0xFF)
	}
	for i := 0; i < 16; i++ {
		p = append(p, hw...)
	}
	return p, nil
}

// dest is where packets go: overridden in tests.
var dest = func(t protocol.WakeTarget) []string {
	out := []string{"255.255.255.255:9"}
	if t.Broadcast != "" && t.Broadcast != "255.255.255.255" {
		out = append(out, net.JoinHostPort(t.Broadcast, "9"), net.JoinHostPort(t.Broadcast, "7"))
	}
	return out
}

// Send sends each target's magic packet to its network's broadcast address and to the local
// broadcast address, three times a little apart (UDP may drop one): the packets that went out.
func Send(targets []protocol.WakeTarget) (int, error) {
	sent := 0
	var firstErr error
	for round := 0; round < 3; round++ {
		if round > 0 {
			time.Sleep(150 * time.Millisecond)
		}
		for _, t := range targets {
			pkt, err := MagicPacket(t.MAC)
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			for _, addr := range dest(t) {
				if err := sendTo(addr, pkt); err != nil {
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				sent++
			}
		}
	}
	if sent == 0 {
		if firstErr == nil {
			firstErr = errors.New("没有可唤醒的网卡")
		}
		return 0, firstErr
	}
	return sent, nil
}

func sendTo(addr string, pkt []byte) error {
	ua, err := net.ResolveUDPAddr("udp4", addr)
	if err != nil {
		return err
	}
	c, err := net.ListenUDP("udp4", nil)
	if err != nil {
		return err
	}
	defer c.Close()
	if err := setBroadcast(c); err != nil {
		return err
	}
	_, err = c.WriteToUDP(pkt, ua)
	return err
}

// Targets is this computer's wired and Wi-Fi interfaces with an IPv4 address on a private
// network, with their broadcast addresses. VPN tunnels (Tailscale) have no MAC and are left out.
func Targets() []protocol.WakeTarget {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []protocol.WakeTarget
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagUp == 0 || len(ifc.HardwareAddr) != 6 {
			continue
		}
		if skipInterface(ifc.Name) {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipn.IP.To4()
			if ip4 == nil || !ip4.IsPrivate() || len(ipn.Mask) < 4 {
				continue
			}
			m := ipn.Mask[len(ipn.Mask)-4:]
			bc := make(net.IP, 4)
			for i := 0; i < 4; i++ {
				bc[i] = ip4[i] | ^m[i]
			}
			out = append(out, protocol.WakeTarget{MAC: ifc.HardwareAddr.String(), Broadcast: bc.String(), Wired: isWired(ifc.Name)})
			break
		}
	}
	return out
}

// Virtual interfaces that have a MAC but can't wake the computer (bridges, VMs, Docker, AWDL).
func skipInterface(name string) bool {
	for _, p := range []string{"bridge", "vmnet", "vboxnet", "docker", "veth", "virbr", "awdl", "llw", "anpi", "ap", "utun", "tailscale", "wg", "br-"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}
