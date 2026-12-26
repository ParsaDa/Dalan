package linktest

import (
	"context"
	"crypto/tls"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// Some carriers take nothing but datagrams. The same measurement runs over them inside a QUIC connection,
// which does what a user's own UDP protocol would do on such a tunnel.

var quicSettings = &quic.Config{EnableDatagrams: true, DisablePathMTUDiscovery: true, KeepAlivePeriod: 2 * time.Second, MaxIdleTimeout: 10 * time.Second}

type streamConn struct {
	*quic.Stream
	conn *quic.Conn
}

func (s streamConn) LocalAddr() net.Addr  { return s.conn.LocalAddr() }
func (s streamConn) RemoteAddr() net.Addr { return s.conn.RemoteAddr() }

// Close drops both directions at once, as closing a TCP connection with unread data does.
func (s streamConn) Close() error {
	s.CancelRead(0)
	s.CancelWrite(0)
	return nil
}

// streamListener hands out the streams of every connection as if each were a connection of its own.
type streamListener struct {
	ln      *quic.Listener
	streams chan net.Conn
	ctx     context.Context
	stop    context.CancelFunc
}

// listenStreams answers on pc: streams go to Accept and datagrams are sent back.
func listenStreams(ctx context.Context, pc net.PacketConn, conf *tls.Config) (*streamListener, error) {
	ln, err := quic.Listen(pc, conf, quicSettings)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	l := &streamListener{ln: ln, streams: make(chan net.Conn), ctx: ctx, stop: stop}
	go func() {
		for {
			conn, err := ln.Accept(ctx)
			if err != nil {
				return
			}
			go l.serve(conn)
			go echoDatagrams(ctx, conn)
		}
	}()
	return l, nil
}

func (l *streamListener) serve(conn *quic.Conn) {
	for {
		stream, err := conn.AcceptStream(l.ctx)
		if err != nil {
			return
		}
		select {
		case l.streams <- streamConn{stream, conn}:
		case <-l.ctx.Done():
			return
		}
	}
}

func echoDatagrams(ctx context.Context, conn *quic.Conn) {
	for {
		msg, err := conn.ReceiveDatagram(ctx)
		if err != nil {
			return
		}
		_ = conn.SendDatagram(msg)
	}
}

func (l *streamListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.streams:
		return c, nil
	case <-l.ctx.Done():
		return nil, net.ErrClosed
	}
}

func (l *streamListener) Addr() net.Addr { return l.ln.Addr() }

func (l *streamListener) Close() error {
	l.stop()
	return l.ln.Close()
}

// streamDialer opens streams to addr over one connection, made at the first dial and again when it breaks.
type streamDialer struct {
	addr string
	conf *tls.Config

	mu   sync.Mutex
	conn *quic.Conn
}

const quicDialWait = 5 * time.Second

func (d *streamDialer) connect(ctx context.Context) (*quic.Conn, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn != nil && d.conn.Context().Err() == nil {
		return d.conn, nil
	}
	ctx, cancel := context.WithTimeout(ctx, quicDialWait)
	defer cancel()
	conn, err := quic.DialAddr(ctx, d.addr, d.conf, quicSettings)
	if err == nil {
		d.conn = conn
	}
	return conn, err
}

func (d *streamDialer) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	conn, err := d.connect(ctx)
	if err != nil {
		return nil, err
	}
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, err
	}
	return streamConn{stream, conn}, nil
}

func (d *streamDialer) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn != nil {
		_ = d.conn.CloseWithError(0, "")
	}
}

// packets is a path that carries single datagrams there and back.
type packets interface {
	send(b []byte) error
	receive(ctx context.Context) ([]byte, error)
}

type quicPackets struct{ conn *quic.Conn }

func (q quicPackets) send(b []byte) error { return q.conn.SendDatagram(b) }
func (q quicPackets) receive(ctx context.Context) ([]byte, error) {
	return q.conn.ReceiveDatagram(ctx)
}

type udpPackets struct{ net.Conn }

func (u udpPackets) send(b []byte) error { _, err := u.Write(b); return err }
func (u udpPackets) receive(ctx context.Context) ([]byte, error) {
	stop := context.AfterFunc(ctx, func() { _ = u.Close() })
	defer stop()
	buf := make([]byte, 1500)
	n, err := u.Read(buf)
	return buf[:n], err
}

// echoPackets answers every datagram on pc until it is closed.
func echoPackets(pc net.PacketConn) {
	buf := make([]byte, 1500)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		_, _ = pc.WriteTo(buf[:n], from)
	}
}

const (
	lossProbes = 100
	lossGap    = 10 * time.Millisecond
	lossSize   = 1000
	lossLinger = time.Second
)

// measureLoss sends numbered datagrams and returns the percentage whose echo never came back.
func measureLoss(ctx context.Context, p packets) (float64, error) {
	ctx, cancel := context.WithTimeout(ctx, lossProbes*lossGap+lossLinger)
	defer cancel()
	back := make(chan int, 1)
	go func() {
		seen := map[uint32]bool{}
		for len(seen) < lossProbes {
			b, err := p.receive(ctx)
			if err != nil {
				break
			}
			if len(b) == lossSize {
				seen[binary.BigEndian.Uint32(b)] = true
			}
		}
		back <- len(seen)
	}()
	probe := make([]byte, lossSize)
	ticker := time.NewTicker(lossGap)
	defer ticker.Stop()
	for i := range lossProbes {
		binary.BigEndian.PutUint32(probe, uint32(i))
		if err := p.send(append([]byte(nil), probe...)); err != nil {
			return 0, err
		}
		<-ticker.C
	}
	got := <-back
	if got == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	return float64(lossProbes-got) * 100 / lossProbes, nil
}
