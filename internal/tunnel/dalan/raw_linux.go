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
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

const (
	ipHead  = 20
	tcpHead = 32 // with a timestamp, as Linux sends it
	flagPSH = 0x08
	flagACK = 0x10
	// tcpWindow is what an idle Linux connection offers, before scaling.
	tcpWindow  = 501
	rawBuffer  = 8 << 20
	rawFlows   = 4096
	closeCheck = 500 * time.Millisecond
)

// rawFlow is what a real connection would know: where both sides are in their streams, and the peer's clock. The end
// that answers carries the flags it heard.
type rawFlow struct {
	seq, ack, echo uint32
	heard          byte
}

type rawKey struct {
	peer netip.AddrPort
	port uint16
}

// raws carry packets as TCP data of connections that were never opened: a filter that looks for the start of a
// connection sees none. They are read before the firewall, and the kernel is kept from answering them.
type raws struct {
	set    portSet
	local  []uint16
	guards []net.Listener
	in     int
	out    int
	acks   int // of four packets that the dialling end sends, how many carry ACK without PSH
	dials  bool
	closed atomic.Bool
	done   chan struct{}

	mu    sync.Mutex
	flows map[rawKey]*rawFlow
	own   map[netip.Addr]netip.Addr // the address of this server that a peer talks to
}

// RawProbe says whether this server allows the sockets that raw packets need.
func RawProbe() error {
	in, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	return unix.Close(in)
}

func assembled(p []bpf.Instruction) *unix.SockFprog {
	raw, _ := bpf.Assemble(p) // the programs here are fixed but for two port numbers
	out := make([]unix.SockFilter, len(raw))
	for i, r := range raw {
		out[i] = unix.SockFilter{Code: r.Op, Jt: r.Jt, Jf: r.Jf, K: r.K}
	}
	return &unix.SockFprog{Len: uint16(len(out)), Filter: (*unix.SockFilter)(unsafe.Pointer(&out[0]))}
}

// guard holds a TCP port that lets nothing in. Without it the kernel would answer each packet with a reset.
func guard(ctx context.Context, host string, port int) (net.Listener, error) {
	silent := assembled([]bpf.Instruction{bpf.RetConstant{Val: 0}})
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var failed error
		err := c.Control(func(fd uintptr) {
			failed = unix.SetsockoptSockFprog(int(fd), unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, silent)
		})
		return errors.Join(err, failed)
	}}
	return lc.Listen(ctx, "tcp4", net.JoinHostPort(host, fmt.Sprint(port)))
}

func openRaws(ctx context.Context, host string, first, count, acks int, dials bool, take taker) (*raws, error) {
	p := &raws{
		set: portSet{first: uint16(first), open: make([]bool, count)}, in: -1, out: -1, acks: acks, dials: dials,
		done: make(chan struct{}), flows: map[rawKey]*rawFlow{}, own: map[netip.Addr]netip.Addr{},
	}
	for i := range count {
		l, err := guard(ctx, host, first+i)
		if err != nil {
			continue
		}
		p.set.open[i] = true
		p.guards = append(p.guards, l)
	}
	p.local = p.set.list()
	err := fmt.Errorf("no TCP port from %d to %d is free for raw packets", first, first+count-1)
	if len(p.local) > 0 {
		err = p.openSockets(first, first+count-1)
	}
	if err != nil {
		close(p.done)
		p.Close()
		return nil, err
	}
	go p.read(take)
	return p, nil
}

func (p *raws) openSockets(first, last int) (err error) {
	if p.out, err = unix.Socket(unix.AF_INET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.IPPROTO_RAW); err != nil {
		return err
	}
	if p.in, err = unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0); err != nil {
		return err
	}
	const drop = 255 // replaced below by the distance to the last instruction
	program := []bpf.Instruction{
		bpf.LoadAbsolute{Off: 9, Size: 1},
		bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: unix.IPPROTO_TCP, SkipTrue: drop},
		bpf.LoadAbsolute{Off: 6, Size: 2},
		bpf.JumpIf{Cond: bpf.JumpBitsSet, Val: 0x3fff, SkipTrue: drop}, // pieces of a larger packet
		bpf.LoadMemShift{Off: 0},
		bpf.LoadIndirect{Off: 2, Size: 2},
		bpf.JumpIf{Cond: bpf.JumpLessThan, Val: uint32(first), SkipTrue: drop},
		bpf.JumpIf{Cond: bpf.JumpGreaterThan, Val: uint32(last), SkipTrue: drop},
		bpf.RetConstant{Val: 1 << 16},
		bpf.RetConstant{Val: 0},
	}
	for i, ins := range program {
		if j, ok := ins.(bpf.JumpIf); ok {
			j.SkipTrue = uint8(len(program) - i - 2)
			program[i] = j
		}
	}
	if err = unix.SetsockoptSockFprog(p.in, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, assembled(program)); err != nil {
		return err
	}
	_ = unix.SetsockoptInt(p.in, unix.SOL_PACKET, unix.PACKET_IGNORE_OUTGOING, 1)
	for _, fd := range []int{p.in, p.out} {
		if unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUFFORCE, rawBuffer) != nil {
			_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, rawBuffer)
		}
		if unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_SNDBUFFORCE, rawBuffer) != nil {
			_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_SNDBUF, rawBuffer)
		}
	}
	wait := unix.NsecToTimeval(closeCheck.Nanoseconds())
	if err = unix.SetsockoptTimeval(p.in, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &wait); err != nil {
		return err
	}
	protocol := binary.NativeEndian.Uint16(binary.BigEndian.AppendUint16(nil, unix.ETH_P_IP))
	return unix.Bind(p.in, &unix.SockaddrLinklayer{Protocol: protocol})
}

func (p *raws) open() portSet { return p.set }

// Close waits for the reader, since the number of a closed socket may soon name another one.
func (p *raws) Close() {
	if p.closed.Swap(true) {
		return
	}
	for _, g := range p.guards {
		_ = g.Close()
	}
	<-p.done
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, fd := range []*int{&p.in, &p.out} {
		if *fd >= 0 {
			_ = unix.Close(*fd)
			*fd = -1
		}
	}
}

func (p *raws) read(take taker) {
	defer close(p.done)
	b := make([]byte, 1<<16)
	for !p.closed.Load() {
		n, _, err := unix.Recvfrom(p.in, b, 0)
		if err != nil {
			if !errors.Is(err, unix.EAGAIN) && !errors.Is(err, unix.EINTR) {
				time.Sleep(time.Millisecond) // a network card that went away
			}
			continue
		}
		if from, to, data, ok := p.parse(b[:n]); ok {
			take(data, from, int(to))
		}
	}
}

// parse gives the data of a segment, where it came from and the port of this server it was sent to.
func (p *raws) parse(b []byte) (from netip.AddrPort, to uint16, data []byte, ok bool) {
	if len(b) < ipHead || b[0]>>4 != 4 {
		return from, 0, nil, false
	}
	size, head := int(binary.BigEndian.Uint16(b[2:])), int(b[0]&15)*4
	if size > len(b) || size < head+20 {
		return from, 0, nil, false
	}
	t := b[head:size]
	offset := int(t[12]>>4) * 4
	if offset < 20 || offset >= len(t) {
		return from, 0, nil, false
	}
	data = t[offset:]
	from = netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[12:16])), binary.BigEndian.Uint16(t))
	to = binary.BigEndian.Uint16(t[2:])
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.own) >= rawFlows {
		clear(p.own)
	}
	p.own[from.Addr()] = netip.AddrFrom4([4]byte(b[16:20]))
	f := p.flow(rawKey{from, to})
	f.ack, f.heard = binary.BigEndian.Uint32(t[4:])+uint32(len(data)), t[13]
	if offset >= tcpHead && t[20] == 1 && t[21] == 1 && t[22] == 8 {
		f.echo = binary.BigEndian.Uint32(t[24:])
	}
	return from, to, data, true
}

// flow needs p.mu.
func (p *raws) flow(k rawKey) *rawFlow {
	f := p.flows[k]
	if f == nil {
		if len(p.flows) >= rawFlows {
			clear(p.flows)
		}
		f = &rawFlow{seq: rand.Uint32(), ack: rand.Uint32()}
		p.flows[k] = f
	}
	return f
}

// source is the address of this server that a peer expects answers from.
func (p *raws) source(peer netip.Addr) (netip.Addr, bool) {
	p.mu.Lock()
	a, ok := p.own[peer]
	p.mu.Unlock()
	if ok {
		return a, true
	}
	a, ok = localFor(peer)
	if ok {
		p.mu.Lock()
		p.own[peer] = a
		p.mu.Unlock()
	}
	return a, ok
}

func (p *raws) sendAny(b []byte, to netip.AddrPort, via int) {
	if via < 0 {
		via = int(p.local[rand.IntN(len(p.local))])
	}
	p.sendTo(b, to, uint16(via))
}

func (p *raws) sendTo(b []byte, to netip.AddrPort, port uint16) {
	from, ok := p.source(to.Addr())
	if !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.out < 0 {
		return
	}
	f := p.flow(rawKey{to, port})
	flags := byte(flagPSH | flagACK)
	if p.dials && rand.IntN(4) < p.acks || !p.dials && f.heard&flagPSH == 0 {
		flags = flagACK
	}
	m := segmentOf(from, to, port, *f, flags, b)
	f.seq += uint32(len(b))
	if flags&flagPSH == 0 { // a gap keeps network cards from joining two packets into one
		f.seq++
	}
	_ = unix.Sendto(p.out, m, 0, &unix.SockaddrInet4{Addr: to.Addr().As4()})
}

func segmentOf(from netip.Addr, to netip.AddrPort, port uint16, f rawFlow, flags byte, data []byte) []byte {
	m := make([]byte, ipHead+tcpHead, ipHead+tcpHead+len(data))
	src, dst := from.As4(), to.Addr().As4()
	m[0], m[8], m[9] = 0x45, 64, unix.IPPROTO_TCP
	binary.BigEndian.PutUint16(m[2:], uint16(cap(m)))
	binary.BigEndian.PutUint16(m[4:], uint16(1+rand.IntN(0xffff)))
	m[6] = 0x40 // do not fragment
	copy(m[12:], src[:])
	copy(m[16:], dst[:])
	t := m[ipHead:]
	binary.BigEndian.PutUint16(t, port)
	binary.BigEndian.PutUint16(t[2:], to.Port())
	binary.BigEndian.PutUint32(t[4:], f.seq)
	binary.BigEndian.PutUint32(t[8:], f.ack)
	t[12], t[13] = tcpHead/4<<4, flags
	binary.BigEndian.PutUint16(t[14:], tcpWindow)
	t[20], t[21], t[22], t[23] = 1, 1, 8, 10
	binary.BigEndian.PutUint32(t[24:], uint32(time.Now().UnixMilli()))
	binary.BigEndian.PutUint32(t[28:], f.echo)
	m = append(m, data...)
	t = m[ipHead:]
	// The checksum covers the addresses, the protocol and the length as well.
	pseudo := append(append(make([]byte, 0, 12+len(t)), m[12:20]...), 0, unix.IPPROTO_TCP, byte(len(t)>>8), byte(len(t)))
	binary.BigEndian.PutUint16(t[16:], checksum(append(pseudo, t...)))
	return m
}

// route of the end that dials goes over pairs of ports in turn; the other end answers on those it heard from,
// which a NAT or a firewall in between knows.
func (p *raws) route(peer netip.Addr, open portSet, hop int, _ bool) route {
	if !p.dials {
		h := newHeard(hop)
		return route{send: func(b []byte) {
			if at, ok := h.next(); ok {
				p.sendTo(b, at.to, uint16(at.via))
			}
		}, hear: h.hear}
	}
	to := open.list()
	w := newWalk(len(p.local), len(to), hop)
	return route{send: func(b []byte) {
		i, j := w.next()
		p.sendTo(b, netip.AddrPortFrom(peer, to[j]), p.local[i])
	}}
}
