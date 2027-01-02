package discovery

import (
	"context"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"

	"anyremote/internal/protocol"
)

const (
	mdnsPort       = 5353
	mdnsTTL        = 120
	mdnsClassFlush = dnsmessage.Class(uint16(dnsmessage.ClassINET) | 0x8000)
	mdnsClassQU    = dnsmessage.Class(uint16(dnsmessage.ClassINET) | 0x8000)
	metaDNSQuery   = "_services._dns-sd._udp.local."
)

var mdnsGroupIPv4 = net.IPv4(224, 0, 0, 251)

// BonjourTXT builds the DNS-SD TXT key-value map for a host, prioritizing physical LAN IPv4s so
// phones try real Wi-Fi/Ethernet addresses ahead of WSL, Docker or overlay adapters.
func BonjourTXT(info protocol.HostInfo, port int) map[string]string {
	if port <= 0 {
		port = info.Port
	}
	if port <= 0 {
		port = protocol.DefaultPort
	}
	gui := "0"
	if info.HasGUI {
		gui = "1"
	}
	addrs := LANIPv4Addresses()
	if len(addrs) == 0 {
		addrs = PrioritizeLANIPv4s(LocalIPv4Addresses(), nil)
	}
	if len(addrs) > 8 {
		addrs = addrs[:8] // keep "addrs=..." well within a single 255-byte DNS TXT string
	}
	name := strings.TrimSpace(strings.ReplaceAll(info.Hostname, "\n", " "))
	name = truncateUTF8Bytes(name, 180)
	return map[string]string{
		"id":    info.HostID,
		"name":  name,
		"gui":   gui,
		"port":  strconv.Itoa(port),
		"addrs": strings.Join(addrs, ","),
		"v":     "1",
	}
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	for len(s) > maxBytes {
		_, size := utf8.DecodeLastRuneInString(s)
		if size <= 0 {
			return s[:maxBytes]
		}
		s = s[:len(s)-size]
	}
	return s
}

func sanitizeDNSLabel(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	for _, suf := range []string{".local.", ".local", ".lan.", ".lan"} {
		if len(s) > len(suf) && strings.EqualFold(s[len(s)-len(suf):], suf) {
			s = s[:len(s)-len(suf)]
			break
		}
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '.' || r < 0x20 || r == 0x7f:
			b.WriteByte('-')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "- ")
	out = truncateUTF8Bytes(out, 63)
	out = strings.Trim(out, "- ")
	if out == "" {
		return fallback
	}
	return out
}

func asciiHostLabel(hostID string) string {
	var b strings.Builder
	b.WriteString("snowremote-")
	for i := 0; i < len(hostID) && b.Len() < 27; i++ {
		c := hostID[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteByte(c)
		case c >= 'A' && c <= 'Z':
			b.WriteByte(c + ('a' - 'A'))
		}
	}
	if b.Len() == len("snowremote-") {
		b.WriteString("host")
	}
	return b.String()
}

type mdnsServiceDef struct {
	serviceFQDN  string // e.g. "_snowremote._tcp.local."
	instanceFQDN string // e.g. "MyPC._snowremote._tcp.local."
}

type mdnsSnapshot struct {
	services []mdnsServiceDef
	hostFQDN string // e.g. "snowremote-0123456789ab.local."
	port     uint16
	txt      []string
	ipv4s    [][4]byte
}

func buildMDNSSnapshot(info protocol.HostInfo, regtypes []string) (mdnsSnapshot, bool) {
	port := info.Port
	if port <= 0 || port > 65535 {
		port = protocol.DefaultPort
	}
	txtMap := BonjourTXT(info, port)
	if txtMap["id"] == "" {
		return mdnsSnapshot{}, false
	}
	keys := make([]string, 0, len(txtMap))
	for k := range txtMap {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	txt := make([]string, 0, len(keys))
	for _, k := range keys {
		pair := k + "=" + txtMap[k]
		txt = append(txt, truncateUTF8Bytes(pair, 255))
	}

	inst := sanitizeDNSLabel(info.Hostname, asciiHostLabel(info.HostID))
	var svcs []mdnsServiceDef
	for _, rt := range regtypes {
		rt = strings.Trim(strings.TrimSpace(rt), ".")
		if rt == "" {
			continue
		}
		svcFQDN := rt + ".local."
		instFQDN := inst + "." + svcFQDN
		if _, err := dnsmessage.NewName(instFQDN); err != nil {
			instFQDN = asciiHostLabel(info.HostID) + "." + svcFQDN
			if _, err := dnsmessage.NewName(instFQDN); err != nil {
				continue
			}
		}
		svcs = append(svcs, mdnsServiceDef{serviceFQDN: svcFQDN, instanceFQDN: instFQDN})
	}
	if len(svcs) == 0 {
		return mdnsSnapshot{}, false
	}

	var ips [][4]byte
	for _, s := range strings.Split(txtMap["addrs"], ",") {
		if ip, err := netip.ParseAddr(strings.TrimSpace(s)); err == nil && ip.Is4() {
			ips = append(ips, ip.As4())
		}
	}
	return mdnsSnapshot{
		services: svcs,
		hostFQDN: asciiHostLabel(info.HostID) + ".local.",
		port:     uint16(port),
		txt:      txt,
		ipv4s:    ips,
	}, true
}

func (snap mdnsSnapshot) ptrResource(svc mdnsServiceDef, ttl uint32) dnsmessage.Resource {
	return dnsmessage.Resource{
		Header: dnsmessage.ResourceHeader{
			Name:  dnsmessage.MustNewName(svc.serviceFQDN),
			Type:  dnsmessage.TypePTR,
			Class: dnsmessage.ClassINET,
			TTL:   ttl,
		},
		Body: &dnsmessage.PTRResource{PTR: dnsmessage.MustNewName(svc.instanceFQDN)},
	}
}

func (snap mdnsSnapshot) srvResource(svc mdnsServiceDef, ttl uint32) dnsmessage.Resource {
	return dnsmessage.Resource{
		Header: dnsmessage.ResourceHeader{
			Name:  dnsmessage.MustNewName(svc.instanceFQDN),
			Type:  dnsmessage.TypeSRV,
			Class: mdnsClassFlush,
			TTL:   ttl,
		},
		Body: &dnsmessage.SRVResource{
			Priority: 0,
			Weight:   0,
			Port:     snap.port,
			Target:   dnsmessage.MustNewName(snap.hostFQDN),
		},
	}
}

func (snap mdnsSnapshot) txtResource(svc mdnsServiceDef, ttl uint32) dnsmessage.Resource {
	return dnsmessage.Resource{
		Header: dnsmessage.ResourceHeader{
			Name:  dnsmessage.MustNewName(svc.instanceFQDN),
			Type:  dnsmessage.TypeTXT,
			Class: mdnsClassFlush,
			TTL:   ttl,
		},
		Body: &dnsmessage.TXTResource{TXT: snap.txt},
	}
}

func (snap mdnsSnapshot) aResources(ttl uint32) []dnsmessage.Resource {
	out := make([]dnsmessage.Resource, 0, len(snap.ipv4s))
	name := dnsmessage.MustNewName(snap.hostFQDN)
	for _, ip := range snap.ipv4s {
		out = append(out, dnsmessage.Resource{
			Header: dnsmessage.ResourceHeader{
				Name:  name,
				Type:  dnsmessage.TypeA,
				Class: mdnsClassFlush,
				TTL:   ttl,
			},
			Body: &dnsmessage.AResource{A: ip},
		})
	}
	return out
}

func (snap mdnsSnapshot) announcementPacket(ttl uint32) ([]byte, error) {
	msg := dnsmessage.Message{
		Header: dnsmessage.Header{Response: true, Authoritative: true},
	}
	for _, svc := range snap.services {
		msg.Answers = append(msg.Answers, snap.ptrResource(svc, ttl))
		if ttl > 0 {
			msg.Answers = append(msg.Answers, snap.srvResource(svc, ttl), snap.txtResource(svc, ttl))
		}
	}
	if ttl > 0 {
		msg.Answers = append(msg.Answers, snap.aResources(ttl)...)
	}
	return msg.Pack()
}

// answerMDNSQuery inspects an incoming mDNS packet and builds a response if any question asks for
// our advertised DNS-SD services, instances, or target host.
func answerMDNSQuery(pkt []byte, snap mdnsSnapshot) (resp []byte, unicast bool, multicast bool) {
	var p dnsmessage.Parser
	hdr, err := p.Start(pkt)
	if err != nil || hdr.Response {
		return nil, false, false
	}
	questions, err := p.AllQuestions()
	if err != nil || len(questions) == 0 {
		return nil, false, false
	}

	var answers, additionals []dnsmessage.Resource
	addedInst := map[string]bool{}
	wantHostA := false

	for _, q := range questions {
		qClass := dnsmessage.Class(uint16(q.Class) & 0x7fff)
		if qClass != dnsmessage.ClassINET && qClass != dnsmessage.ClassANY {
			continue
		}
		qu := uint16(q.Class)&0x8000 != 0
		qName := q.Name.String()
		matched := false

		if strings.EqualFold(qName, metaDNSQuery) && (q.Type == dnsmessage.TypePTR || q.Type == dnsmessage.TypeALL) {
			for _, svc := range snap.services {
				answers = append(answers, dnsmessage.Resource{
					Header: dnsmessage.ResourceHeader{
						Name:  dnsmessage.MustNewName(metaDNSQuery),
						Type:  dnsmessage.TypePTR,
						Class: dnsmessage.ClassINET,
						TTL:   mdnsTTL,
					},
					Body: &dnsmessage.PTRResource{PTR: dnsmessage.MustNewName(svc.serviceFQDN)},
				})
			}
			matched = true
		}

		for _, svc := range snap.services {
			if strings.EqualFold(qName, svc.serviceFQDN) && (q.Type == dnsmessage.TypePTR || q.Type == dnsmessage.TypeALL) {
				answers = append(answers, snap.ptrResource(svc, mdnsTTL))
				if !addedInst[svc.instanceFQDN] {
					addedInst[svc.instanceFQDN] = true
					additionals = append(additionals, snap.srvResource(svc, mdnsTTL), snap.txtResource(svc, mdnsTTL))
					wantHostA = true
				}
				matched = true
			} else if strings.EqualFold(qName, svc.instanceFQDN) {
				switch q.Type {
				case dnsmessage.TypeTXT:
					answers = append(answers, snap.txtResource(svc, mdnsTTL))
					matched = true
				case dnsmessage.TypeSRV:
					answers = append(answers, snap.srvResource(svc, mdnsTTL))
					wantHostA = true
					matched = true
				case dnsmessage.TypeALL:
					answers = append(answers, snap.srvResource(svc, mdnsTTL), snap.txtResource(svc, mdnsTTL))
					wantHostA = true
					matched = true
				}
			}
		}

		if strings.EqualFold(qName, snap.hostFQDN) && (q.Type == dnsmessage.TypeA || q.Type == dnsmessage.TypeALL) {
			answers = append(answers, snap.aResources(mdnsTTL)...)
			matched = true
		}

		if matched {
			if qu {
				unicast = true
			} else {
				multicast = true
			}
		}
	}

	if len(answers) == 0 {
		return nil, false, false
	}
	if wantHostA {
		additionals = append(additionals, snap.aResources(mdnsTTL)...)
	}
	msg := dnsmessage.Message{
		Header:      dnsmessage.Header{ID: hdr.ID, Response: true, Authoritative: true},
		Answers:     answers,
		Additionals: additionals,
	}
	raw, err := msg.Pack()
	if err != nil {
		return nil, false, false
	}
	return raw, unicast, multicast
}

func openMDNSMulticastConn() (*net.UDPConn, *ipv4.PacketConn, error) {
	lc := net.ListenConfig{Control: setMDNSSocketReuse}
	pc, err := lc.ListenPacket(context.Background(), "udp4", "0.0.0.0:5353")
	if err != nil {
		return nil, nil, err
	}
	uconn, ok := pc.(*net.UDPConn)
	if !ok {
		_ = pc.Close()
		return nil, nil, net.InvalidAddrError("not a UDPConn")
	}
	p4 := ipv4.NewPacketConn(uconn)
	_ = p4.SetMulticastLoopback(true)
	_ = p4.SetMulticastTTL(255)
	joinMDNSInterfaces(p4)
	return uconn, p4, nil
}

func joinMDNSInterfaces(p4 *ipv4.PacketConn) []net.Interface {
	group := &net.UDPAddr{IP: mdnsGroupIPv4}
	var active []net.Interface
	for _, iface := range PhysicalLANInterfaces() {
		if iface.Flags&net.FlagMulticast == 0 {
			continue
		}
		_ = p4.JoinGroup(&iface, group)
		active = append(active, iface)
	}
	return active
}

func sendMDNSMulticast(uconn *net.UDPConn, p4 *ipv4.PacketConn, payload []byte) {
	dst := &net.UDPAddr{IP: mdnsGroupIPv4, Port: mdnsPort}
	var writeMu sync.Mutex
	ifaces := joinMDNSInterfaces(p4)
	if len(ifaces) == 0 {
		_, _ = uconn.WriteToUDP(payload, dst)
		return
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	sent := false
	for i := range ifaces {
		if p4.SetMulticastInterface(&ifaces[i]) == nil {
			if _, err := uconn.WriteToUDP(payload, dst); err == nil {
				sent = true
			}
		}
	}
	if !sent {
		_, _ = uconn.WriteToUDP(payload, dst)
	}
}

// AdvertiseMDNS runs a pure-Go RFC 6762 / RFC 6763 mDNS & DNS-SD responder for _snowremote._tcp
// (and _anyremote._tcp for backward compatibility), allowing iPhones, iPads and other peers to
// discover Windows and Linux hosts without UDP broadcast or external system daemons.
func AdvertiseMDNS(ctx context.Context, infoProvider func() protocol.HostInfo) error {
	uconn, p4, err := openMDNSMulticastConn()
	if err != nil {
		return err
	}
	regtypes := []string{protocol.BonjourType, protocol.LegacyBonjourType}

	var sendMu sync.Mutex
	announce := func(ttl uint32) {
		snap, ok := buildMDNSSnapshot(infoProvider(), regtypes)
		if !ok {
			return
		}
		pkt, err := snap.announcementPacket(ttl)
		if err != nil {
			return
		}
		sendMu.Lock()
		sendMDNSMulticast(uconn, p4, pkt)
		sendMu.Unlock()
	}

	go func() {
		<-ctx.Done()
		announce(0)
		_ = uconn.Close()
	}()

	go func() {
		buf := make([]byte, 9000)
		for {
			n, remote, err := uconn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			snap, ok := buildMDNSSnapshot(infoProvider(), regtypes)
			if !ok {
				continue
			}
			resp, unicast, multicast := answerMDNSQuery(buf[:n], snap)
			if len(resp) == 0 {
				continue
			}
			if remote != nil && remote.Port != mdnsPort {
				unicast = true
			}
			if unicast && remote != nil {
				_, _ = uconn.WriteToUDP(resp, remote)
			}
			if multicast {
				sendMu.Lock()
				sendMDNSMulticast(uconn, p4, resp)
				sendMu.Unlock()
			}
		}
	}()

	go func() {
		for _, d := range []time.Duration{0, time.Second, 3 * time.Second} {
			if d > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(d):
				}
			}
			announce(mdnsTTL)
		}
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				announce(mdnsTTL)
			}
		}
	}()

	return nil
}

func buildMDNSQueryPacket(unicast bool) ([]byte, error) {
	cls := dnsmessage.ClassINET
	if unicast {
		cls = mdnsClassQU
	}
	msg := dnsmessage.Message{
		Questions: []dnsmessage.Question{
			{
				Name:  dnsmessage.MustNewName(protocol.BonjourType + ".local."),
				Type:  dnsmessage.TypePTR,
				Class: cls,
			},
			{
				Name:  dnsmessage.MustNewName(protocol.LegacyBonjourType + ".local."),
				Type:  dnsmessage.TypePTR,
				Class: cls,
			},
		},
	}
	return msg.Pack()
}

// parseMDNSDiscoveredHosts extracts advertised SnowRemote hosts from an mDNS response packet.
func parseMDNSDiscoveredHosts(pkt []byte, fromIP net.IP, local []netip.Prefix) []DiscoveredHost {
	var p dnsmessage.Parser
	hdr, err := p.Start(pkt)
	if err != nil || !hdr.Response {
		return nil
	}
	_ = p.SkipAllQuestions()
	answers, _ := p.AllAnswers()
	_ = p.SkipAllAuthorities()
	additionals, _ := p.AllAdditionals()
	all := append(answers, additionals...)
	if len(all) == 0 {
		return nil
	}

	hostAddrs := map[string][]string{}
	srvTargets := map[string]string{}
	srvPorts := map[string]int{}
	for _, r := range all {
		owner := strings.ToLower(r.Header.Name.String())
		switch body := r.Body.(type) {
		case *dnsmessage.AResource:
			ip := netip.AddrFrom4(body.A)
			if IsUsableLANIPv4(ip) {
				hostAddrs[owner] = append(hostAddrs[owner], ip.String())
			}
		case *dnsmessage.SRVResource:
			srvTargets[owner] = strings.ToLower(body.Target.String())
			srvPorts[owner] = int(body.Port)
		}
	}

	snowSuf := "." + strings.ToLower(protocol.BonjourType) + ".local."
	legacySuf := "." + strings.ToLower(protocol.LegacyBonjourType) + ".local."

	var out []DiscoveredHost
	seenID := map[string]bool{}
	for _, r := range all {
		txtBody, ok := r.Body.(*dnsmessage.TXTResource)
		if !ok || r.Header.TTL == 0 {
			continue
		}
		rawOwner := r.Header.Name.String()
		lowOwner := strings.ToLower(rawOwner)
		var instLabel string
		switch {
		case strings.HasSuffix(lowOwner, snowSuf):
			instLabel = rawOwner[:len(rawOwner)-len(snowSuf)]
		case strings.HasSuffix(lowOwner, legacySuf):
			instLabel = rawOwner[:len(rawOwner)-len(legacySuf)]
		default:
			continue
		}

		kv := map[string]string{}
		for _, entry := range txtBody.TXT {
			if k, v, ok := strings.Cut(entry, "="); ok && k != "" {
				kv[k] = v
			}
		}
		id := strings.TrimSpace(kv["id"])
		if id == "" || seenID[id] {
			continue
		}
		port, _ := strconv.Atoi(strings.TrimSpace(kv["port"]))
		if port <= 0 {
			port = srvPorts[lowOwner]
		}
		if port <= 0 || port > 65535 {
			port = protocol.DefaultPort
		}

		var rawIPs []string
		if kv["addrs"] != "" {
			rawIPs = append(rawIPs, strings.Split(kv["addrs"], ",")...)
		}
		if target := srvTargets[lowOwner]; target != "" {
			rawIPs = append(rawIPs, hostAddrs[target]...)
		}
		if ip4 := fromIP.To4(); ip4 != nil {
			rawIPs = append(rawIPs, ip4.String())
		}
		ips := PrioritizeLANIPv4s(rawIPs, local)
		if len(ips) == 0 {
			continue
		}
		pStr := strconv.Itoa(port)
		eps := make([]string, 0, len(ips))
		for _, ip := range ips {
			eps = append(eps, net.JoinHostPort(ip, pStr))
		}
		name := strings.TrimSpace(kv["name"])
		if name == "" {
			name = instLabel
		}
		seenID[id] = true
		out = append(out, DiscoveredHost{
			Host: protocol.HostInfo{
				HostID:   id,
				Hostname: name,
				Port:     port,
				HasGUI:   kv["gui"] != "0",
			},
			Endpoint: eps[0],
			Others:   eps[1:],
			Source:   "lan",
		})
	}
	return out
}

func (s *Scanner) listenAndQueryMDNS(ctx context.Context) {
	if runtime.GOOS == "ios" {
		// On iOS, BonjourBrowser.swift uses NWBrowser with the standard Local Network permission.
		return
	}
	ingest := func(pkt []byte, remote *net.UDPAddr) {
		var fromIP net.IP
		if remote != nil {
			fromIP = remote.IP
		}
		for _, h := range parseMDNSDiscoveredHosts(pkt, fromIP, LocalLANPrefixes()) {
			s.Upsert(h)
		}
	}

	// Ephemeral UDP socket sends QU queries so unicast responses arrive even when port 5353 is busy.
	uquery, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	var up4 *ipv4.PacketConn
	if err == nil {
		up4 = ipv4.NewPacketConn(uquery)
		go func() {
			<-ctx.Done()
			_ = uquery.Close()
		}()
		go func() {
			buf := make([]byte, 9000)
			for {
				n, remote, err := uquery.ReadFromUDP(buf)
				if err != nil {
					return
				}
				ingest(buf[:n], remote)
			}
		}()
	}

	// Shared :5353 multicast listener catches unsolicited announcements and QM replies.
	mconn, mp4, merr := openMDNSMulticastConn()
	if merr == nil {
		go func() {
			<-ctx.Done()
			_ = mconn.Close()
		}()
		go func() {
			buf := make([]byte, 9000)
			for {
				n, remote, err := mconn.ReadFromUDP(buf)
				if err != nil {
					return
				}
				ingest(buf[:n], remote)
			}
		}()
	}

	if uquery == nil && mconn == nil {
		return
	}

	quPkt, _ := buildMDNSQueryPacket(true)
	qmPkt, _ := buildMDNSQueryPacket(false)
	dst := &net.UDPAddr{IP: mdnsGroupIPv4, Port: mdnsPort}
	sendQueries := func() {
		if uquery != nil && len(quPkt) > 0 {
			if up4 != nil {
				sendMDNSMulticast(uquery, up4, quPkt)
			} else {
				_, _ = uquery.WriteToUDP(quPkt, dst)
			}
		}
		if mconn != nil && mp4 != nil && len(qmPkt) > 0 {
			sendMDNSMulticast(mconn, mp4, qmPkt)
		}
	}

	sendQueries()
	ticker := time.NewTicker(6 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sendQueries()
		}
	}
}
