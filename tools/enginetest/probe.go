package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/quic-go/quic-go"
	utls "github.com/refraction-networking/utls"
	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"
)

// What the probe looks like on the wire. Each is opened from both sides, since a filter may treat them differently.
const (
	kindTLS    = "tls"
	kindHTTP   = "http"
	kindRandom = "random"
	kindQUIC   = "quic"
	kindUDP    = "udp"
	kindPing   = "ping"
)

var probeKinds = []string{kindTLS, kindHTTP, kindRandom, kindQUIC, kindUDP, kindPing}

// The usual kinds are the ways the Dalan Tunnel takes anyway. The others draw a filter's eye and run only by name.
var usualKinds = []string{kindTLS, kindUDP, kindPing}

const (
	probeSlot  = 32 * time.Second
	probeWork  = 30 * time.Second
	probeTries = 3
	tryFor     = 9 * time.Second
	quietFor   = 3 * time.Second

	streamBytes = 10 << 20
	streamPace  = 5 << 20 // bytes per second, low enough for a busy line and high enough to see a throttle
	piece       = 16 << 10

	packetBytes = 1200
	udpPackets  = 3000
	udpEvery    = time.Millisecond
	pingPackets = 1500
	pingEvery   = 3 * time.Millisecond

	windowFor = 500 * time.Millisecond
	markLen   = 32
)

// Probe is what one side saw of one connection. The side that receives counts; the sending one only notes that it tried.
type Probe struct {
	Round    int    `json:"round"`
	Kind     string `json:"kind"`
	Opener   string `json:"opener"`
	To       string `json:"to"`
	Try      int    `json:"try"`
	At       string `json:"at"`
	Counted  bool   `json:"counted"`
	Sent     int64  `json:"sent"`
	Arrived  int64  `json:"arrived"`
	Last     int64  `json:"last"`               // the highest packet number that came, counted from 1
	SlowedAt int64  `json:"slowedAt,omitempty"` // bytes that had come when the speed fell for good
	End      string `json:"end"`
}

const (
	endAll    = "all arrived"
	endNoConn = "no connection"
	endQuiet  = "went silent"
	endClosed = "was closed"
	endTime   = "ran out of time"
	endSent   = "sent"
)

type probeTurn struct {
	kind, opener string
	round        int
	at           time.Time
}

func probeTimetable(kinds []string, rounds int, every time.Duration, start time.Time) []probeTurn {
	var all []probeTurn
	for r := range rounds {
		at := start.Add(time.Duration(r) * every)
		for _, k := range kinds {
			for _, o := range []string{sideIran, sideAbroad} {
				all = append(all, probeTurn{k, o, r + 1, at})
				at = at.Add(probeSlot)
			}
		}
	}
	return all
}

func other(side string) string {
	if side == sideIran {
		return sideAbroad
	}
	return sideIran
}

// prober plays one turn for one side.
type prober struct {
	p    Plan
	side string
	t    probeTurn
	peer string
	udp  int

	mu  sync.Mutex
	out []Probe
}

func (b *prober) note(to string, try int, r Probe) {
	r.Round, r.Kind, r.Opener, r.To, r.Try = b.t.round, b.t.kind, b.t.opener, to, try+1
	r.At = time.Now().UTC().Format(time.RFC3339)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.out = append(b.out, r)
}

func runProbes(ctx context.Context, p Plan, side string, turns []probeTurn, out io.Writer) error {
	for _, t := range turns {
		if time.Since(t.at) > 2*time.Second {
			fmt.Fprintf(os.Stderr, "%s round %d: too late, left out\n", t.kind, t.round)
			continue
		}
		select {
		case <-time.After(time.Until(t.at)):
		case <-ctx.Done():
			return ctx.Err()
		}
		fmt.Fprintf(os.Stderr, "%s  round %d  %s opened from %s\n", time.Now().UTC().Format("15:04:05"), t.round, t.kind, t.opener)
		found, err := playProbe(ctx, p, side, t)
		if err != nil {
			fmt.Fprintln(os.Stderr, "  ", p.hide(err.Error()))
		}
		for _, r := range found {
			if err := json.NewEncoder(out).Encode(r); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func playProbe(ctx context.Context, p Plan, side string, t probeTurn) ([]Probe, error) {
	ctx, cancel := context.WithDeadline(ctx, t.at.Add(probeWork))
	defer cancel()
	first, err := p.probePort()
	if err != nil {
		return nil, err
	}
	b := &prober{p: p, side: side, t: t, peer: p.Abroad, udp: first}
	if side == sideAbroad {
		b.peer = p.Iran
	}
	switch {
	case side == t.opener:
		time.Sleep(time.Second) // the other side has to listen first
		err = b.open(ctx)
	case t.kind == kindPing: // the kernel of the other side answers
	case t.kind == kindUDP:
		err = b.answerUDP(ctx)
	default:
		err = b.listen(ctx)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.out, err
}

func (b *prober) open(ctx context.Context) error {
	for try := range probeTries {
		if b.t.kind == kindPing {
			if err := b.ping(ctx, try); err != nil {
				return err
			}
			continue
		}
		var wg sync.WaitGroup
		for _, to := range []string{b.side, other(b.side)} {
			wg.Go(func() {
				tctx, cancel := context.WithTimeout(ctx, tryFor)
				defer cancel()
				if b.t.kind == kindUDP {
					b.sendOrGetUDP(tctx, to, try)
				} else {
					b.stream(tctx, to, try)
				}
			})
		}
		wg.Wait()
	}
	return nil
}

// mark opens every connection and packet. It looks random and says, to those who know the secret, what follows.
func (b *prober) mark(to string, try int) []byte {
	m := make([]byte, markLen)
	_, _ = rand.Read(m[:markLen/2])
	copy(m[markLen/2:], b.proof(m[:markLen/2], to, try))
	return m
}

func (b *prober) proof(nonce []byte, to string, try int) []byte {
	h := hmac.New(sha256.New, []byte(b.p.Secret))
	h.Write(nonce)
	fmt.Fprint(h, b.t.kind, to, try)
	return h.Sum(nil)[:markLen/2]
}

func (b *prober) read(m []byte) (to string, try int, ok bool) {
	for _, to := range []string{sideIran, sideAbroad} {
		for try := range probeTries {
			if hmac.Equal(m[markLen/2:markLen], b.proof(m[:markLen/2], to, try)) {
				return to, try, true
			}
		}
	}
	return "", 0, false
}

type stream interface {
	io.ReadWriteCloser
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
}

func (b *prober) stream(ctx context.Context, to string, try int) {
	c, err := b.dial(ctx)
	if err == nil {
		_, err = c.Write(b.mark(to, try))
	}
	if err != nil {
		b.note(to, try, Probe{Counted: to == b.side, End: endNoConn})
		return
	}
	defer c.Close()
	b.carry(ctx, c, to, try)
}

func (b *prober) carry(ctx context.Context, c stream, to string, try int) {
	end, _ := ctx.Deadline()
	if to == b.side {
		r := receive(c, end)
		if b.t.kind == kindQUIC { // it slows down at every lost packet, so a fall says nothing
			r.SlowedAt = 0
		}
		b.note(to, try, r)
		return
	}
	b.note(to, try, Probe{Sent: feed(c, end), End: endSent})
}

// feed sends at a steady pace, then waits for the other side to close, so that nothing is lost at the end.
func feed(c stream, end time.Time) (sent int64) {
	_ = c.SetWriteDeadline(end)
	_ = c.SetReadDeadline(end)
	buf := make([]byte, piece)
	seed := mrand.NewChaCha8([32]byte{1})
	start := time.Now()
	for sent < streamBytes {
		_, _ = seed.Read(buf)
		n, err := c.Write(buf)
		sent += int64(n)
		if err != nil {
			return sent
		}
		time.Sleep(time.Duration(float64(sent)/streamPace*float64(time.Second)) - time.Since(start))
	}
	_, _ = c.Read(buf[:1])
	return sent
}

func receive(c stream, end time.Time) Probe {
	r := Probe{Counted: true, Sent: streamBytes}
	var marks []int64
	buf := make([]byte, chunk)
	window := time.Now().Add(windowFor)
	for r.Arrived < streamBytes {
		quiet := time.Now().Add(quietFor)
		if quiet.After(end) {
			quiet = end
		}
		_ = c.SetReadDeadline(quiet)
		n, err := c.Read(buf)
		for time.Now().After(window) {
			marks = append(marks, r.Arrived)
			window = window.Add(windowFor)
		}
		r.Arrived += int64(n)
		if err != nil {
			var late net.Error
			switch {
			case (!errors.As(err, &late) || !late.Timeout()) && time.Until(end) > time.Second: // later, the sender gave up
				r.End = endClosed
			case time.Until(end) > time.Second:
				r.End = endQuiet
			default:
				r.End = endTime
			}
			break
		}
	}
	if r.Arrived >= streamBytes {
		r.End = endAll
	}
	r.SlowedAt = fellAt(append(marks, r.Arrived))
	return r
}

// fellAt finds where the speed fell below a quarter of the pace and stayed there. It returns 0 when it did not, or
// when the connection never was fast.
func fellAt(marks []int64) int64 {
	const fast, slow = streamPace / 4 * 3, streamPace / 4
	at, best, low := int64(0), int64(0), 0
	for i := 1; i < len(marks)-1; i++ { // the last window is not a whole one
		speed := (marks[i] - marks[i-1]) * int64(time.Second/windowFor)
		best = max(best, speed)
		if speed >= slow {
			low = 0
			continue
		}
		if low == 0 {
			at = marks[i-1]
		}
		low++
	}
	if low < 3 || best < fast {
		return 0
	}
	return at
}

// name is the domain on the way to the server it belongs to. The other way it would tie the domain to a foreign address.
func (b *prober) name() string {
	if b.side == sideAbroad {
		return b.p.Domain
	}
	return ""
}

func (b *prober) dial(ctx context.Context) (stream, error) {
	if b.t.kind == kindQUIC {
		conf := &tls.Config{ServerName: b.name(), InsecureSkipVerify: true, NextProtos: []string{"h3"}} //nolint:gosec // the mark proves who it is
		q, err := quic.DialAddr(ctx, net.JoinHostPort(b.peer, fmt.Sprint(b.udp)), conf, &quic.Config{MaxIdleTimeout: tryFor})
		if err != nil {
			return nil, err
		}
		s, err := q.OpenStreamSync(ctx)
		return quicStream{s, q}, err
	}
	d := &net.Dialer{Control: useBBR}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(b.peer, fmt.Sprint(b.p.Port)))
	if err != nil {
		return nil, err
	}
	switch b.t.kind {
	case kindTLS:
		t := utls.UClient(c, &utls.Config{ServerName: b.name(), InsecureSkipVerify: true}, utls.HelloChrome_Auto) //nolint:gosec // the mark proves who it is
		if err := t.HandshakeContext(ctx); err != nil {
			c.Close()
			return nil, err
		}
		return t, nil
	case kindHTTP:
		if _, err := fmt.Fprintf(c, "POST /upload HTTP/1.1\r\nHost: %s\r\nContent-Type: application/octet-stream\r\nContent-Length: %d\r\n\r\n",
			cmp.Or(b.name(), b.peer), streamBytes+markLen); err != nil {
			c.Close()
			return nil, err
		}
		_ = c.SetReadDeadline(time.Now().Add(openWait))
		r := bufio.NewReader(c)
		for line := " "; strings.TrimSpace(line) != ""; { // http.ReadResponse would take the data for its body
			if line, err = r.ReadString('\n'); err != nil {
				c.Close()
				return nil, err
			}
		}
		return readFirst{c, r}, nil
	}
	return c, nil
}

// readFirst gives what a buffered reader already took before the connection itself.
type readFirst struct {
	net.Conn
	r io.Reader
}

func (r readFirst) Read(p []byte) (int, error) { return r.r.Read(p) }

type quicStream struct {
	*quic.Stream
	conn *quic.Conn
}

func (q quicStream) Close() error { return q.conn.CloseWithError(0, "") }

func (b *prober) listen(ctx context.Context) error {
	cert, key := b.p.certificate()
	if b.side == sideAbroad { // the domain's own files are on the Iran server only
		cert, key = b.p.path("cert.pem"), b.p.path("key.pem")
	}
	pair, err := tls.LoadX509KeyPair(cert, key)
	if err != nil {
		return err
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	if b.t.kind == kindQUIC {
		conf := &tls.Config{Certificates: []tls.Certificate{pair}, NextProtos: []string{"h3"}, MinVersion: tls.VersionTLS13}
		l, err := quic.ListenAddr(fmt.Sprintf("0.0.0.0:%d", b.udp), conf, &quic.Config{MaxIdleTimeout: tryFor})
		if err != nil {
			return err
		}
		defer l.Close()
		for {
			q, err := l.Accept(ctx)
			if err != nil {
				return nil //nolint:nilerr // the turn is over
			}
			wg.Go(func() {
				if s, err := q.AcceptStream(ctx); err == nil {
					b.answer(ctx, quicStream{s, q})
				}
			})
		}
	}
	l, err := (&net.ListenConfig{Control: useBBR}).Listen(ctx, "tcp", fmt.Sprintf("0.0.0.0:%d", b.p.Port))
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	defer l.Close()
	for {
		c, err := l.Accept()
		if err != nil {
			return nil //nolint:nilerr // the turn is over
		}
		wg.Go(func() {
			switch b.t.kind {
			case kindTLS:
				b.answer(ctx, tls.Server(c, &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13}))
			case kindHTTP:
				_ = c.SetReadDeadline(time.Now().Add(openWait))
				r := bufio.NewReader(c)
				if _, err := http.ReadRequest(r); err != nil {
					c.Close()
					return
				}
				_, _ = fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Length: %d\r\n\r\n", streamBytes)
				b.answer(ctx, readFirst{c, r})
			default:
				b.answer(ctx, c)
			}
		})
	}
}

func (b *prober) answer(ctx context.Context, c stream) {
	defer c.Close()
	m := make([]byte, markLen)
	_ = c.SetReadDeadline(time.Now().Add(openWait))
	if _, err := io.ReadFull(c, m); err != nil {
		return
	}
	if to, try, ok := b.read(m); ok {
		ctx, cancel := context.WithTimeout(ctx, tryFor)
		defer cancel()
		b.carry(ctx, c, to, try)
	}
}

// A UDP packet is the mark, its number from 1 and random filling; number 0 asks the other side to start sending.
func (b *prober) packet(m []byte, number uint32) []byte {
	pk := make([]byte, packetBytes)
	_, _ = rand.Read(pk)
	copy(pk, m)
	binary.BigEndian.PutUint32(pk[markLen:], number)
	return pk
}

func (b *prober) flood(ctx context.Context, m []byte, send func([]byte) error) (sent int64) {
	t := time.NewTicker(udpEvery)
	defer t.Stop()
	for n := uint32(1); n <= udpPackets; n++ {
		if send(b.packet(m, n)) == nil {
			sent++
		}
		select {
		case <-t.C:
		case <-ctx.Done():
			return sent
		}
	}
	return sent
}

type tally struct {
	r    Probe
	seen time.Time
}

func (t *tally) add(number int64) {
	t.r.Arrived, t.r.Last, t.seen = t.r.Arrived+1, max(t.r.Last, number), time.Now()
}

func (t *tally) result(sent int64) Probe {
	t.r.Counted, t.r.Sent, t.r.End = true, sent, endAll
	switch {
	case t.r.Arrived == 0:
		t.r.End = endNoConn
	case t.r.Last < sent*9/10:
		t.r.End = endQuiet
	}
	return t.r
}

func (b *prober) sendOrGetUDP(ctx context.Context, to string, try int) {
	c, err := (&net.Dialer{}).DialContext(ctx, "udp", net.JoinHostPort(b.peer, fmt.Sprint(b.udp)))
	if err != nil {
		b.note(to, try, Probe{Counted: to == b.side, End: endNoConn})
		return
	}
	defer c.Close()
	m := b.mark(to, try)
	if to != b.side {
		b.note(to, try, Probe{Sent: b.flood(ctx, m, func(pk []byte) error { _, err := c.Write(pk); return err }), End: endSent})
		return
	}
	end, _ := ctx.Deadline()
	var got tally
	buf := make([]byte, packetBytes)
	for start := time.Now(); time.Now().Before(end); {
		if got.r.Arrived == 0 && time.Since(start) < quietFor {
			_, _ = c.Write(b.packet(m, 0))
		} else if time.Since(got.seen) > quietFor {
			break
		}
		_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
		n, err := c.Read(buf)
		for ; err == nil; n, err = c.Read(buf) {
			if n == packetBytes && [markLen]byte(buf) == [markLen]byte(m) {
				got.add(int64(binary.BigEndian.Uint32(buf[markLen:])))
			}
		}
	}
	b.note(to, try, got.result(udpPackets))
}

func (b *prober) answerUDP(ctx context.Context) error {
	pc, err := (&net.ListenConfig{}).ListenPacket(ctx, "udp", fmt.Sprintf("0.0.0.0:%d", b.udp))
	if err != nil {
		return err
	}
	defer pc.Close()
	_ = pc.(*net.UDPConn).SetReadBuffer(4 << 20)
	stop := context.AfterFunc(ctx, func() { _ = pc.SetReadDeadline(time.Now()) })
	defer stop()
	type flow struct {
		tally
		to  string
		try int
	}
	flows := map[[markLen]byte]*flow{}
	var wg sync.WaitGroup
	defer wg.Wait()
	buf := make([]byte, packetBytes)
	for ctx.Err() == nil {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			break
		}
		if n != packetBytes {
			continue
		}
		m := [markLen]byte(buf)
		f := flows[m]
		if f == nil {
			to, try, ok := b.read(m[:])
			if !ok {
				continue
			}
			f = &flow{to: to, try: try}
			flows[m] = f
			if to != b.side {
				wg.Go(func() {
					b.note(to, try, Probe{Sent: b.flood(ctx, m[:], func(pk []byte) error { _, err := pc.WriteTo(pk, from); return err }), End: endSent})
				})
			}
		}
		if f.to == b.side {
			f.add(int64(binary.BigEndian.Uint32(buf[markLen:])))
		}
	}
	for _, f := range flows {
		if f.to == b.side {
			b.note(f.to, f.try, f.result(udpPackets))
		}
	}
	return nil
}

func (b *prober) ping(ctx context.Context, try int) error {
	c, err := icmp.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		return err
	}
	defer c.Close()
	peer := &net.IPAddr{IP: net.ParseIP(b.peer)}
	id := mrand.IntN(1 << 16)
	m := b.mark(b.side, try)
	var got tally
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 2*packetBytes)
		for {
			n, from, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			msg, err := icmp.ParseMessage(1, buf[:n])
			if err != nil || msg.Type != ipv4.ICMPTypeEchoReply || from.String() != b.peer {
				continue
			}
			if e, ok := msg.Body.(*icmp.Echo); ok && e.ID == id {
				got.add(int64(e.Seq))
			}
		}
	}()
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for n := 1; n <= pingPackets && ctx.Err() == nil; n++ {
		msg := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: id, Seq: n, Data: b.packet(m, uint32(n))}}
		pk, err := msg.Marshal(nil)
		if err != nil {
			return err
		}
		_, _ = c.WriteTo(pk, peer)
		<-t.C
	}
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	<-done
	b.note(b.side, try, got.result(pingPackets))
	return nil
}

// useBBR keeps a few lost packets from looking like a throttle; a kernel without BBR keeps its own.
func useBBR(_, _ string, c syscall.RawConn) error {
	return c.Control(func(fd uintptr) {
		_ = syscall.SetsockoptString(int(fd), syscall.IPPROTO_TCP, syscall.TCP_CONGESTION, "bbr")
	})
}
