package dalan

import (
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const (
	// heardKept and heardFresh bound the pairs an end answers on: a NAT forgets one that is silent.
	heardKept  = 1024
	heardFresh = 15 * time.Second
)

// place is where a packet came from and the port of this server it came to.
type place struct {
	to  netip.AddrPort
	via int
}

type heardPlace struct {
	place
	left int
	at   time.Time
}

// heard answers a peer behind a NAT, which lets a packet in only on a pair of ports that one went out on. Each
// pair takes hop answers for every packet that came over it, and more only when no other is left.
type heard struct {
	hop   int
	mu    sync.Mutex
	known map[place]*heardPlace
	all   []*heardPlace
	ready []*heardPlace
	turn  int
	swept time.Time
}

func newHeard(hop int) *heard { return &heard{hop: max(hop, 1), known: map[place]*heardPlace{}} }

func (h *heard) hear(from netip.AddrPort, via int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	at := place{netip.AddrPortFrom(from.Addr().Unmap(), from.Port()), via}
	p := h.known[at]
	if p == nil {
		p = &heardPlace{place: at}
		h.known[at] = p
		h.all = append(h.all, p)
	}
	p.at = now
	h.forget(now)
	if p.left == 0 {
		h.ready = append(h.ready, p)
	}
	p.left = h.hop
}

// forget drops the pairs that went silent, and the oldest when there are too many. It needs h.mu.
func (h *heard) forget(now time.Time) {
	if len(h.all) <= heardKept && now.Sub(h.swept) < time.Second {
		return
	}
	h.swept = now
	extra := len(h.all) - heardKept
	h.all = slices.DeleteFunc(h.all, func(p *heardPlace) bool {
		if extra <= 0 && now.Sub(p.at) <= heardFresh {
			return false
		}
		extra--
		p.left = 0
		delete(h.known, p.place)
		return true
	})
}

// next gives the pair for one packet, the one heard last first; false means that nothing came yet.
func (h *heard) next() (place, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.ready) > 0 {
		p := h.ready[len(h.ready)-1]
		if p.left > 0 {
			if p.left--; p.left == 0 {
				h.ready = h.ready[:len(h.ready)-1]
			}
			return p.place, true
		}
		h.ready = h.ready[:len(h.ready)-1]
	}
	if len(h.all) == 0 {
		return place{}, false
	}
	h.turn++
	return h.all[h.turn%len(h.all)].place, true
}

// localFor is the address this server talks to a peer from.
func localFor(peer netip.Addr) (netip.Addr, bool) {
	c, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(peer, 9))) // sends nothing
	if err != nil {
		return netip.Addr{}, false
	}
	defer c.Close()
	a, ok := netip.AddrFromSlice(c.LocalAddr().(*net.UDPAddr).IP)
	return a.Unmap(), ok
}
