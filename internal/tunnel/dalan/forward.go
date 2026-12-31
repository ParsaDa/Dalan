package dalan

import (
	"context"
	"io"
	"math/rand/v2"
	"net"
	"strconv"
	"sync"
	"time"
)

const (
	targetWait = 10 * time.Second
	flowIdle   = 2 * time.Minute
)

// carry joins a user's connection and a stream until both directions ended.
func carry(conn net.Conn, st *Stream) {
	var once sync.Once
	broken := func() {
		once.Do(func() {
			st.Reset()
			if tcp, ok := conn.(*net.TCPConn); ok {
				_ = tcp.SetLinger(0)
			}
			_ = conn.Close()
		})
	}
	var both sync.WaitGroup
	both.Go(func() {
		if _, err := io.Copy(conn, st); err != nil {
			broken()
			return
		}
		if tcp, ok := conn.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
	})
	both.Go(func() {
		if _, err := io.Copy(st, conn); err != nil {
			broken()
			return
		}
		_ = st.CloseWrite()
	})
	both.Wait()
	_ = st.Close()
	_ = conn.Close()
}

func (t *tunnel) acceptUsers(l net.Listener, forward uint16) {
	for {
		conn, err := l.Accept()
		if err != nil {
			if t.ctx.Err() != nil {
				return
			}
			time.Sleep(50 * time.Millisecond) // out of file descriptors, for one: try again rather than close the door
			continue
		}
		go func() {
			s, index := t.route(forward)
			if s == nil {
				_ = conn.Close()
				return
			}
			st, err := s.Open(index)
			if err != nil {
				_ = conn.Close()
				return
			}
			carry(conn, st)
		}()
	}
}

func (t *tunnel) deliver(st *Stream) {
	if int(st.Forward) >= len(t.cfg.Forwards) || t.cfg.Forwards[st.Forward].UDP {
		st.Reset()
		return
	}
	ctx, cancel := context.WithTimeout(t.ctx, targetWait)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", t.cfg.Forwards[st.Forward].Target)
	if err != nil {
		st.Reset()
		return
	}
	carry(conn, st)
}

// flow is one UDP conversation: a user's address at the entry, a socket to the target at the exit.
type flow struct {
	id    uint32
	send  func([]byte)
	close func()
	last  time.Time
}

type flows struct {
	mu   sync.Mutex
	byID map[uint32]*flow
	byIP map[string]*flow
	next uint32
}

func newFlows() *flows {
	return &flows{byID: map[uint32]*flow{}, byIP: map[string]*flow{}, next: rand.Uint32()}
}

// sweep forgets conversations that said nothing for flowIdle.
func (f *flows) sweep(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, fl := range f.byID {
		if now.Sub(fl.last) > flowIdle {
			delete(f.byID, id)
			fl.close()
		}
	}
	for ip, fl := range f.byIP {
		if f.byID[fl.id] != fl {
			delete(f.byIP, ip)
		}
	}
}

func (t *tunnel) acceptPackets(pc net.PacketConn, forward uint16) {
	b := make([]byte, 64<<10)
	for {
		n, from, err := pc.ReadFrom(b)
		if err != nil {
			if t.ctx.Err() != nil {
				return
			}
			continue
		}
		by, index := t, forward
		if t.down() {
			if other, i := t.backup(forward); other != nil {
				by, index = other, i
			}
		}
		f := by.flows
		key := t.name + " " + strconv.Itoa(int(forward)) + " " + from.String()
		f.mu.Lock()
		fl := f.byIP[key]
		if fl == nil {
			f.next++
			fl = &flow{id: f.next, send: func(p []byte) { _, _ = pc.WriteTo(p, from) }, close: func() {}}
			f.byIP[key], f.byID[fl.id] = fl, fl
		}
		fl.last = time.Now()
		f.mu.Unlock()
		if s := by.session(0); s != nil {
			s.SendDatagram(fl.id, index, b[:n])
		}
	}
}

// packet delivers a datagram from the other end; at the exit its first one opens the socket to the target.
func (t *tunnel) packet(id uint32, forward uint16, p []byte) {
	f := t.flows
	f.mu.Lock()
	fl := f.byID[id]
	if fl == nil && !t.cfg.Entry && int(forward) < len(t.cfg.Forwards) && t.cfg.Forwards[forward].UDP {
		if conn, err := (&net.Dialer{}).DialContext(t.ctx, "udp", t.cfg.Forwards[forward].Target); err == nil {
			fl = &flow{id: id, send: func(p []byte) { _, _ = conn.Write(p) }, close: func() { _ = conn.Close() }}
			f.byID[id] = fl
			go t.answers(conn, fl, forward)
		}
	}
	if fl != nil {
		fl.last = time.Now()
	}
	f.mu.Unlock()
	if fl != nil {
		fl.send(p)
	}
}

func (t *tunnel) answers(conn net.Conn, fl *flow, forward uint16) {
	b := make([]byte, 64<<10)
	for {
		n, err := conn.Read(b)
		t.flows.mu.Lock()
		current := t.flows.byID[fl.id] == fl
		if err == nil {
			fl.last = time.Now()
		}
		t.flows.mu.Unlock()
		if !current {
			return
		}
		if err != nil { // the target's port was closed for a moment
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if s := t.session(0); s != nil {
			s.SendDatagram(fl.id, forward, b[:n])
		}
	}
}
