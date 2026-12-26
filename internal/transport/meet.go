package transport

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"sync/atomic"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"

	"anyremote/internal/protocol"
)

// Both ends on networks that give another port for everyone they talk to. Neither can be told where
// the other is, but many such routers just count up. Then the two agree on a port each will soon
// come to: both open meetPorts ports, all toward the one the other named. Whatever else took ports
// in between, one of them is the one named, and what is sent from there gets in at the other end.
//
// It takes counting at both ends. With ports at random at one of them, as many packets as
// punch.go allows would meet about twice in a hundred tries, so that isn't tried.
const (
	meetPorts = 64
	meetHold  = 1500 * time.Millisecond
	meetLook  = 400 * time.Millisecond
	meetStep  = 64  // between two ports of a router that counts, others' use of it included
	meetNot   = "-" // said instead of an address: this end's ports don't count up
)

// meetAhead is how many steps from the last port seen the named one is, by round. Others may take that
// many before ours open; it is near once, as the step may really be half of what it looked like.
var meetAhead = [...]int{40, 24, 60}

const meetRounds = len(meetAhead)

func stunAnswer(b []byte) (id [stun.TransactionIDSize]byte, at netip.AddrPort, ok bool) {
	r := &stun.Message{Raw: append([]byte(nil), b...)}
	var x stun.XORMappedAddress
	if r.Decode() != nil || r.Type != stun.BindingSuccess || x.GetFrom(r) != nil {
		return id, at, false
	}
	ip, ok := netip.AddrFromSlice(x.IP)
	return r.TransactionID, netip.AddrPortFrom(ip.Unmap(), uint16(x.Port)), ok
}

// countsUp says by how much these ports, in the order they were given, go up.
func countsUp(ports []uint16) (step int, ok bool) {
	if len(ports) < 3 {
		return 0, false
	}
	for i, p := range ports[1:] {
		d := int(p) - int(ports[i])
		if d < 1 || d > meetStep {
			return 0, false
		}
		for d != 0 {
			step, d = d, step%d
		}
	}
	return step, true
}

// meetAt is a public port of ours that isn't in use yet and will be soon, ahead steps from the last.
func (pu *punch) meetAt(here natSeen, ahead int) (netip.AddrPort, bool) {
	conn, err := pu.net.Net.ListenUDP("udp4", &net.UDPAddr{IP: here.local.AsSlice()})
	if err != nil {
		return netip.AddrPort{}, false
	}
	defer conn.Close()
	asked := map[[stun.TransactionIDSize]byte]int{}
	for i, to := range here.servers[:min(len(here.servers), 5)] {
		if m, err := stun.Build(stun.TransactionID, stun.BindingRequest); err == nil {
			asked[m.TransactionID] = i
			_, _ = conn.WriteTo(m.Raw, net.UDPAddrFromAddrPort(to))
		}
	}
	seen := make([]uint16, len(here.servers))
	var public netip.Addr
	end := time.Now().Add(meetLook)
	buf := make([]byte, 1500)
	for n := 0; len(asked) > 0; {
		_ = conn.SetReadDeadline(end)
		k, _, err := conn.ReadFrom(buf)
		if err != nil {
			break
		}
		id, at, ok := stunAnswer(buf[:k])
		i, ours := asked[id]
		if !ok || !ours {
			continue
		}
		delete(asked, id)
		if public.IsValid() && at.Addr() != public {
			return netip.AddrPort{}, false // several addresses: no telling which is next
		}
		public, seen[i] = at.Addr(), at.Port()
		if n++; n == 3 {
			end = time.Now().Add(meetLook / 5) // enough; the others only if they are quick
		}
	}
	seen = slices.DeleteFunc(seen, func(p uint16) bool { return p == 0 })
	step, ok := countsUp(seen)
	if !ok {
		return netip.AddrPort{}, false
	}
	port := int(seen[len(seen)-1]) + step*ahead
	return netip.AddrPortFrom(public, uint16(port)), port <= 65535
}

// meeting is where the other end says it will be: at an address it is known to have, or nowhere.
func (pu *punch) meeting(s string) (netip.AddrPort, bool) {
	at, err := netip.ParseAddrPort(s)
	if err != nil {
		return at, false
	}
	pu.mu.Lock()
	defer pu.mu.Unlock()
	return at, slices.ContainsFunc(pu.theirs, func(t netip.AddrPort) bool { return t.Addr() == at.Addr() })
}

// meet has both ends come to a port the other named. The one who made the offer names first; the
// other opens its ports as it answers, and keeps them until it hears of the next round.
func (p *Peer) meet(ctx context.Context, here natSeen) {
	pu := p.punch
	say := func(round int) bool {
		at, ok := pu.meetAt(here, meetAhead[round])
		s := meetNot
		if ok {
			s = at.String()
		}
		p.emit(protocol.WebRTCCandidatePayload{Meet: s})
		return ok
	}
	var heard string
	hear := func() bool {
		select {
		case heard = <-pu.meets:
			return true
		case <-ctx.Done():
			return false
		}
	}
	// open is whether they met; until is when to give up, or nil for the other end's next word.
	open := func(at netip.AddrPort, until <-chan time.Time) (met, more bool) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		pu.mu.Lock()
		pu.sprayed += meetPorts
		pu.mu.Unlock()
		got := p.listenMany(ctx, here.local, at, meetPorts, true)
		next := pu.meets
		if until != nil {
			next = nil
		}
		var way transport.UDPConn
		select {
		case way = <-got:
		case <-until:
			more = true
		case heard = <-next:
			more = true
		}
		cancel()
		if way == nil {
			way = <-got // it may have come just now
		}
		if way != nil {
			p.relay(way, here.local, at)
		}
		return way != nil, more
	}
	if p.offered {
		for round := range meetRounds {
			if !say(round) || !hear() {
				return
			}
			at, ok := pu.meeting(heard)
			if !ok {
				return
			}
			if met, more := open(at, time.After(meetHold)); met || !more {
				return
			}
		}
		return
	}
	if !hear() {
		return
	}
	for round := range meetRounds {
		at, ok := pu.meeting(heard)
		if !ok || !say(round) {
			return
		}
		if met, more := open(at, nil); met || !more {
			return
		}
	}
}

// Some routers take many new ports at once for an attack and cut the device off for a while. While
// ports are tried, STUN servers are asked all along; when they fall silent it is over at once.
const (
	watchFirst = 600 * time.Millisecond
	watchEvery = 250 * time.Millisecond
	watchLimit = 1250 * time.Millisecond // of silence, five questions to each server
)

// watch calls cut when this device's network stops answering, until ctx ends. It is false when
// nothing answers to begin with.
func (pu *punch) watch(ctx context.Context, here natSeen, cut func()) bool {
	conn, err := pu.net.Net.ListenUDP("udp4", &net.UDPAddr{IP: here.local.AsSlice()})
	if err != nil {
		return false
	}
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	var last atomic.Int64
	first := make(chan struct{}, 1)
	go func() {
		buf := make([]byte, 1500)
		for {
			k, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			a, ok := from.(*net.UDPAddr)
			if _, _, answer := stunAnswer(buf[:k]); !ok || !answer || !slices.Contains(here.servers, unmapped(a.AddrPort())) {
				continue
			}
			last.Store(time.Now().UnixNano())
			select {
			case first <- struct{}{}:
			default:
			}
		}
	}()
	ask := func() {
		for _, to := range here.servers[:min(len(here.servers), 3)] {
			if m, err := stun.Build(stun.TransactionID, stun.BindingRequest); err == nil {
				_, _ = conn.WriteTo(m.Raw, net.UDPAddrFromAddrPort(to))
			}
		}
	}
	ask()
	again, end := time.After(watchFirst/2), time.After(watchFirst)
	for up := false; !up; {
		select {
		case <-first:
			up = true
		case <-again:
			ask()
		case <-end:
			_ = conn.Close()
			return false
		case <-ctx.Done():
			return false
		}
	}
	go func() {
		tick := time.NewTicker(watchEvery)
		defer tick.Stop()
		asked := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			now := time.Now()
			if now.Sub(asked) > 3*watchEvery {
				last.Store(now.UnixNano()) // this device was asleep, not the network
			}
			asked = now
			if now.Sub(time.Unix(0, last.Load())) > watchLimit {
				pu.mu.Lock()
				pu.cut = true
				pu.mu.Unlock()
				pu.env.gate.halt(here.local)
				cut()
				return
			}
			ask()
		}
	}()
	return true
}
