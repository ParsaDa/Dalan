// Package gameping pings the servers matches run on, which answer nothing but a ping.
package gameping

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
	"time"

	"golang.org/x/net/bpf"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

const (
	// AnswerWait is how long an echo may take before it counts as lost.
	AnswerWait = 1500 * time.Millisecond
	findRounds = 2
	findGap    = 300 * time.Millisecond
	payload    = 32
)

// ErrNoAnswer means none of the addresses answered a ping.
var ErrNoAnswer = errors.New("no address answers a ping")

// Trip is one echo: how long it took, or that no answer came.
type Trip struct {
	Ms float64 `json:"ms"`
	// WayMs is the part of Ms spent on the way to the server that sent the ping; 0 is this server itself.
	WayMs float64 `json:"wayMs,omitempty"`
	Lost  bool    `json:"lost,omitempty"`
}

type pinger struct {
	conn *icmp.PacketConn
	raw  bool
	id   int

	mu      sync.Mutex
	waiting map[uint16]chan time.Time
	seq     uint16
}

// listen prefers the ping socket of the kernel, which hands over this socket's own answers only.
func listen() (*pinger, error) {
	p := &pinger{waiting: map[uint16]chan time.Time{}, id: int(rand.Uint32() & 0xffff)}
	conn, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err != nil {
		if conn, err = icmp.ListenPacket("ip4:icmp", "0.0.0.0"); err != nil {
			return nil, err
		}
		p.raw = true
		onlyAnswersTo(conn, p.id)
	}
	p.conn = conn
	go p.read()
	return p, nil
}

// onlyAnswersTo drops other programs' pings in the kernel: a tunnel that runs in ping would fill the buffer.
func onlyAnswersTo(conn *icmp.PacketConn, id int) {
	filter, err := bpf.Assemble([]bpf.Instruction{
		bpf.LoadMemShift{Off: 0},
		bpf.LoadIndirect{Off: 0, Size: 1},
		bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: 0, SkipTrue: 3},
		bpf.LoadIndirect{Off: 4, Size: 2},
		bpf.JumpIf{Cond: bpf.JumpNotEqual, Val: uint32(id), SkipTrue: 1},
		bpf.RetConstant{Val: 1 << 16},
		bpf.RetConstant{Val: 0},
	})
	if err == nil {
		_ = conn.IPv4PacketConn().SetBPF(filter)
	}
}

func (p *pinger) close() { _ = p.conn.Close() }

func (p *pinger) read() {
	b := make([]byte, 1500)
	for {
		n, _, err := p.conn.ReadFrom(b)
		at := time.Now()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		m, err := icmp.ParseMessage(1, b[:n])
		if err != nil || m.Type != ipv4.ICMPTypeEchoReply {
			continue
		}
		echo, ok := m.Body.(*icmp.Echo)
		if !ok || (p.raw && echo.ID != p.id) {
			continue
		}
		p.mu.Lock()
		if answer, ok := p.waiting[uint16(echo.Seq)]; ok {
			answer <- at
			delete(p.waiting, uint16(echo.Seq))
		}
		p.mu.Unlock()
	}
}

// send starts one echo; the result comes on the channel once it is answered or given up on.
func (p *pinger) send(ctx context.Context, to netip.Addr) <-chan Trip {
	out := make(chan Trip, 1)
	answer := make(chan time.Time, 1)
	p.mu.Lock()
	p.seq++
	seq := p.seq
	p.waiting[seq] = answer
	p.mu.Unlock()
	data := make([]byte, payload)
	binary.BigEndian.PutUint64(data, rand.Uint64())
	message, _ := (&icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: p.id, Seq: int(seq), Data: data}}).Marshal(nil)
	var dst net.Addr = &net.UDPAddr{IP: to.AsSlice()}
	if p.raw {
		dst = &net.IPAddr{IP: to.AsSlice()}
	}
	start := time.Now()
	_, err := p.conn.WriteTo(message, dst)
	go func() {
		trip := Trip{Lost: true}
		if err == nil {
			wait := time.NewTimer(AnswerWait)
			defer wait.Stop()
			select {
			case at := <-answer:
				trip = Trip{Ms: float64(at.Sub(start).Microseconds()) / 1000}
			case <-wait.C:
			case <-ctx.Done():
			}
		}
		p.mu.Lock()
		delete(p.waiting, seq)
		p.mu.Unlock()
		out <- trip
	}()
	return out
}

// find returns the first address of the list that answers.
func (p *pinger) find(ctx context.Context, addrs []netip.Addr) (netip.Addr, error) {
	answered := make([]bool, len(addrs))
	for round := range findRounds {
		if round > 0 && !sleep(ctx, findGap) {
			return netip.Addr{}, ctx.Err()
		}
		trips := make([]<-chan Trip, len(addrs))
		for i, a := range addrs {
			trips[i] = p.send(ctx, a)
		}
		for i := range trips {
			if !(<-trips[i]).Lost {
				answered[i] = true
			}
		}
		for i, ok := range answered {
			if ok {
				return addrs[i], nil
			}
		}
	}
	if ctx.Err() != nil {
		return netip.Addr{}, ctx.Err()
	}
	return netip.Addr{}, ErrNoAnswer
}

// Ping sends count echoes, one every gap, to the first address that answers, and reports each in order.
func Ping(ctx context.Context, addrs []netip.Addr, count int, gap time.Duration, each func(Trip)) (netip.Addr, error) {
	p, err := listen()
	if err != nil {
		return netip.Addr{}, err
	}
	defer p.close()
	target, err := p.find(ctx, addrs)
	if err != nil {
		return netip.Addr{}, err
	}
	sent := make(chan (<-chan Trip), count)
	go func() {
		defer close(sent)
		start := time.Now()
		for i := range count {
			// Counted from the start, so the small delay of each sleep does not add up over minutes.
			if i > 0 && !sleep(ctx, time.Until(start.Add(time.Duration(i)*gap))) {
				return
			}
			sent <- p.send(ctx, target)
		}
	}()
	for trip := range sent {
		t := <-trip
		if ctx.Err() != nil {
			break
		}
		each(t)
	}
	return target, ctx.Err()
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
