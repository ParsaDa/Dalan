package dalan

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
)

const (
	maxPorts  = 1024
	dialPorts = 256
	// A filter seen on 2026-12-31 ends every flow after six packets.
	defaultHop = 4
	udpBuffer  = 1 << 20
)

// portSet is a range of ports with those that another program holds left out.
type portSet struct {
	first uint16
	open  []bool
}

func (s portSet) list() []uint16 {
	var out []uint16
	for i, ok := range s.open {
		if ok {
			out = append(out, s.first+uint16(i))
		}
	}
	return out
}

// size is how many bytes a set of ports takes on the wire.
func (s portSet) size() int { return 4 + (len(s.open)+7)/8 }

func (s portSet) bytes() []byte {
	b := binary.BigEndian.AppendUint16(nil, s.first)
	b = binary.BigEndian.AppendUint16(b, uint16(len(s.open)))
	bits := make([]byte, (len(s.open)+7)/8)
	for i, ok := range s.open {
		if ok {
			bits[i/8] |= 1 << (i % 8)
		}
	}
	return append(b, bits...)
}

func readPortSet(b []byte) (s portSet, ok bool) {
	if len(b) < 4 {
		return s, false
	}
	s.first = binary.BigEndian.Uint16(b)
	n := int(binary.BigEndian.Uint16(b[2:]))
	if n == 0 || n > maxPorts || int(s.first)+n > 1<<16 || len(b) < 4+(n+7)/8 {
		return s, false
	}
	s.open = make([]bool, n)
	any := false
	for i := range s.open {
		s.open[i] = b[4+i/8]&(1<<(i%8)) != 0
		any = any || s.open[i]
	}
	return s, any
}

// wires carry packets to the other end: many UDP ports, or ping.
type wires interface {
	open() portSet
	// sendAny sends from the port via, or from any when that is anyPort.
	sendAny(b []byte, to netip.AddrPort, via int)
	// route sends to a peer that has these ports open; nat says that only answers reach it.
	route(peer netip.Addr, open portSet, hop int, nat bool) route
	Close()
}

const anyPort = -1

// route sends the packets of one link; hear, where it is set, learns from each packet that came.
type route struct {
	send func([]byte)
	hear func(from netip.AddrPort, via int)
}

// taker gets each packet that arrived, with the port it came to, and says whether it came from the other end.
type taker func(b []byte, from netip.AddrPort, via int) bool

// ports are the UDP sockets of one end. It listens on all of them and sends from all of them.
type ports struct {
	set   portSet
	socks []*net.UDPConn
}

func openPorts(ctx context.Context, host string, first, count int, take taker) (*ports, error) {
	p := &ports{set: portSet{first: uint16(first), open: make([]bool, count)}}
	for i := range count {
		pc, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp4", net.JoinHostPort(host, fmt.Sprint(first+i)))
		if err != nil {
			continue
		}
		c := pc.(*net.UDPConn)
		_ = c.SetReadBuffer(udpBuffer)
		_ = c.SetWriteBuffer(udpBuffer)
		p.set.open[i] = true
		p.socks = append(p.socks, c)
	}
	if len(p.socks) == 0 {
		return nil, fmt.Errorf("no UDP port from %d to %d can be opened", first, first+count-1)
	}
	for i, c := range p.socks {
		go func() {
			b := make([]byte, 2048)
			for {
				n, from, err := c.ReadFromUDPAddrPort(b)
				if err != nil {
					if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
						return
					}
					continue
				}
				take(b[:n], from, i)
			}
		}()
	}
	return p, nil
}

func (p *ports) open() portSet { return p.set }

func (p *ports) Close() {
	for _, c := range p.socks {
		_ = c.Close()
	}
}

func (p *ports) sendAny(b []byte, to netip.AddrPort, via int) {
	if via < 0 {
		via = rand.IntN(len(p.socks))
	}
	_, _ = p.socks[via].WriteToUDPAddrPort(b, to)
}

// walk visits every pair of a local and a remote port once before any comes again, each for hop packets.
type walk struct {
	mu                sync.Mutex
	local, remote     int
	pos, step         int
	hop, left         int
	fromPort, forPort int
}

func newWalk(local, remote, hop int) *walk {
	n := local * remote
	w := &walk{local: local, remote: remote, hop: hop, pos: rand.IntN(n), step: 1}
	for n > 2 {
		if s := n/3 + rand.IntN(n/3+1); gcd(s, n) == 1 {
			w.step = s
			break
		}
	}
	return w
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func (w *walk) next() (local, remote int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.left == 0 {
		w.pos = (w.pos + w.step) % (w.local * w.remote)
		w.fromPort, w.forPort = w.pos%w.local, w.pos/w.local
		w.left = w.hop
	}
	w.left--
	return w.fromPort, w.forPort
}

// route sends to a peer over ever new pairs of ports, or to one behind a NAT over those it used.
func (p *ports) route(peer netip.Addr, open portSet, hop int, nat bool) route {
	if nat {
		h := newHeard(hop)
		return route{send: func(b []byte) {
			if at, ok := h.next(); ok {
				_, _ = p.socks[at.via].WriteToUDPAddrPort(b, at.to)
			}
		}, hear: h.hear}
	}
	to := open.list()
	w := newWalk(len(p.socks), len(to), hop)
	return route{send: func(b []byte) {
		i, j := w.next()
		_, _ = p.socks[i].WriteToUDPAddrPort(b, netip.AddrPortFrom(peer, to[j]))
	}}
}
