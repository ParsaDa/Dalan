package dalan

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
	"time"
)

const (
	echoReply   = 0
	echoRequest = 8
	echoHead    = 8
	// pingHop is how many requests share an id, as one run of ping would.
	pingHop    = 32
	pingBuffer = 8 << 20
	// A reply repeats the id of a request no older than echoFresh, while NAT still knows it.
	echoesKept = 64
	echoFresh  = 10 * time.Second
)

type echoed struct {
	id, seq uint16
	at      time.Time
}

// pings carry packets in ping. The dialling end sends requests and the other answers with replies to them,
// so firewalls and NAT see an ordinary ping. Both see the answers of the kernels too, which open with no key.
type pings struct {
	conn  *net.IPConn
	dials bool

	mu     sync.Mutex
	id     uint16
	seq    uint16
	left   int
	asking map[netip.Addr]echoed // the request being looked at, for the answer to a greeting
	heard  map[netip.Addr][]echoed
	turn   int
}

func openPings(ctx context.Context, host string, dials bool, take taker) (*pings, error) {
	pc, err := (&net.ListenConfig{}).ListenPacket(ctx, "ip4:icmp", host)
	if err != nil {
		return nil, err
	}
	p := &pings{conn: pc.(*net.IPConn), dials: dials, asking: map[netip.Addr]echoed{}, heard: map[netip.Addr][]echoed{}}
	deepen(p.conn, pingBuffer)
	go p.read(ctx, take)
	return p, nil
}

// PingProbe says whether this server allows the raw socket that ping needs.
func PingProbe() error {
	pc, err := (&net.ListenConfig{}).ListenPacket(context.Background(), "ip4:icmp", "0.0.0.0")
	if err != nil {
		return err
	}
	return pc.Close()
}

func (p *pings) read(ctx context.Context, take taker) {
	kind := byte(echoRequest)
	if p.dials {
		kind = echoReply
	}
	b := make([]byte, 2048)
	for {
		n, from, err := p.conn.ReadFromIP(b)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		addr, ok := netip.AddrFromSlice(from.IP)
		if !ok || n <= echoHead || b[0] != kind || b[1] != 0 {
			continue
		}
		addr = addr.Unmap()
		if p.dials {
			take(b[echoHead:n], netip.AddrPortFrom(addr, 1), 0)
			continue
		}
		e := echoed{binary.BigEndian.Uint16(b[4:]), binary.BigEndian.Uint16(b[6:]), time.Now()}
		p.mu.Lock()
		p.asking[addr] = e
		p.mu.Unlock()
		ours := take(b[echoHead:n], netip.AddrPortFrom(addr, 1), 0)
		p.mu.Lock()
		delete(p.asking, addr)
		if ours {
			p.hear(addr, e)
		}
		p.mu.Unlock()
	}
}

func (p *pings) hear(from netip.Addr, e echoed) {
	h := append(p.heard[from], e)
	for len(h) > echoesKept || len(h) > 1 && e.at.Sub(h[0].at) > echoFresh {
		h = h[1:]
	}
	p.heard[from] = h
}

// next gives the id and number of a packet to addr; false means that addr has asked nothing.
func (p *pings) next(addr netip.Addr) (echoed, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dials {
		if p.left == 0 {
			p.id, p.seq, p.left = uint16(rand.Uint32()), 0, pingHop
		}
		p.left--
		p.seq++
		return echoed{id: p.id, seq: p.seq}, true
	}
	if e, ok := p.asking[addr]; ok {
		return e, true
	}
	h := p.heard[addr]
	if len(h) == 0 {
		return echoed{}, false
	}
	p.turn++
	return h[p.turn%len(h)], true
}

func (p *pings) open() portSet { return portSet{first: 1, open: []bool{true}} }

func (p *pings) Close() { _ = p.conn.Close() }

func (p *pings) sendAny(b []byte, to netip.AddrPort, _ int) {
	p.sendTo(b, to.Addr(), p.address(to.Addr()))
}

func (p *pings) route(peer netip.Addr, _ portSet, _ int, _ bool) route {
	at := p.address(peer)
	return route{send: func(b []byte) { p.sendTo(b, peer, at) }}
}

func (*pings) address(a netip.Addr) *net.IPAddr { return &net.IPAddr{IP: a.AsSlice()} }

func (p *pings) sendTo(b []byte, peer netip.Addr, at *net.IPAddr) {
	e, ok := p.next(peer)
	if !ok {
		return
	}
	kind := byte(echoReply)
	if p.dials {
		kind = echoRequest
	}
	m := make([]byte, echoHead, echoHead+len(b))
	m[0] = kind
	binary.BigEndian.PutUint16(m[4:], e.id)
	binary.BigEndian.PutUint16(m[6:], e.seq)
	m = append(m, b...)
	binary.BigEndian.PutUint16(m[2:], checksum(m))
	_, _ = p.conn.WriteToIP(m, at)
}

func checksum(b []byte) uint16 {
	var sum uint32
	for ; len(b) > 1; b = b[2:] {
		sum += uint32(b[0])<<8 | uint32(b[1])
	}
	if len(b) == 1 {
		sum += uint32(b[0]) << 8
	}
	for sum>>16 != 0 {
		sum = sum&0xffff + sum>>16
	}
	return ^uint16(sum)
}
