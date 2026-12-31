package dalan

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// wire is one end of a path that can go silent: writes succeed and nothing arrives any more.
type wire struct {
	net.Conn
	silent *atomic.Bool
}

func (w wire) Write(p []byte) (int, error) {
	if w.silent.Load() {
		return len(p), nil
	}
	return w.Conn.Write(p)
}

// tcpPair joins two sessions with a loopback TCP connection.
func tcpPair(t *testing.T) (a, b wire) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	x, err := net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	y, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	silent := new(atomic.Bool)
	return wire{x, silent}, wire{y, silent}
}

type pair struct {
	entry, exit *Session
	next        uint32
}

func newPair(t *testing.T, onStream func(*Stream), onDatagram func(uint32, uint16, []byte)) *pair {
	t.Helper()
	p := &pair{entry: newSession([16]byte{1}, nil, nil), exit: newSession([16]byte{1}, onStream, onDatagram)}
	t.Cleanup(func() { p.entry.Close(); p.exit.Close() })
	return p
}

func (p *pair) join(t *testing.T) wire {
	t.Helper()
	a, b := tcpPair(t)
	p.next++
	p.entry.Attach(p.next, rankHTTPS, a)
	p.exit.Attach(p.next, rankHTTPS, b)
	return a
}

func echo(s *Stream) {
	_, _ = io.Copy(s, s)
	_ = s.CloseWrite()
}

func noise(n int) []byte {
	b := make([]byte, n)
	r := rand.NewChaCha8([32]byte{7})
	_, _ = r.Read(b)
	return b
}

// roundTrip sends data through an echoing stream and compares what comes back; during runs meanwhile.
func roundTrip(t *testing.T, p *pair, data []byte, during func()) {
	t.Helper()
	s, err := p.entry.Open(0)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_, _ = s.Write(data)
		_ = s.CloseWrite()
	}()
	if during != nil {
		go during()
	}
	type result struct {
		sum [32]byte
		n   int64
		err error
	}
	done := make(chan result, 1)
	go func() {
		h := sha256.New()
		n, err := io.Copy(h, s)
		done <- result{[32]byte(h.Sum(nil)), n, err}
	}()
	select {
	case r := <-done:
		if r.err != nil || r.n != int64(len(data)) || r.sum != sha256.Sum256(data) {
			t.Fatalf("got %d of %d bytes, same=%v, err=%v", r.n, len(data), r.sum == sha256.Sum256(data), r.err)
		}
	case <-time.After(40 * time.Second):
		t.Fatal("the transfer hangs")
	}
}

func TestDataSurvivesACutPath(t *testing.T) {
	p := newPair(t, echo, nil)
	p.join(t)
	cut := p.join(t)
	roundTrip(t, p, noise(64<<20), func() {
		for range 6 {
			time.Sleep(20 * time.Millisecond)
			old := cut
			cut = p.join(t)
			_ = old.Close()
		}
	})
}

func TestDataSurvivesLosingEveryPath(t *testing.T) {
	p := newPair(t, echo, nil)
	one := p.join(t)
	roundTrip(t, p, noise(64<<20), func() {
		time.Sleep(30 * time.Millisecond)
		_ = one.Close()
		time.Sleep(300 * time.Millisecond)
		p.join(t)
	})
}

func TestSilentPathIsLeft(t *testing.T) {
	p := newPair(t, echo, nil)
	p.join(t)
	quiet := p.join(t)
	start := time.Now()
	roundTrip(t, p, noise(64<<20), func() {
		time.Sleep(20 * time.Millisecond)
		quiet.silent.Store(true)
	})
	// The race detector alone makes 64 MB take seconds on a busy machine.
	if took := time.Since(start); took > 15*time.Second {
		t.Fatalf("leaving the silent path took %v", took)
	}
}

func TestSlowReaderDoesNotBlockOthers(t *testing.T) {
	stuck := make(chan *Stream, 1)
	p := newPair(t, func(s *Stream) {
		if s.Forward == 1 {
			stuck <- s
			return
		}
		echo(s)
	}, nil)
	p.join(t)
	slow, err := p.entry.Open(1)
	if err != nil {
		t.Fatal(err)
	}
	var written atomic.Int64
	go func() {
		b := make([]byte, 32<<10)
		for {
			n, err := slow.Write(b)
			written.Add(int64(n))
			if err != nil {
				return
			}
		}
	}()
	<-stuck
	time.Sleep(200 * time.Millisecond)
	roundTrip(t, p, noise(8<<20), nil)
	if n := written.Load(); n > firstWindow+sendBuffer+maxChunk {
		t.Fatalf("a reader that reads nothing was sent %d bytes", n)
	}
}

func TestHalfCloseAndReset(t *testing.T) {
	p := newPair(t, func(s *Stream) {
		if s.Forward == 1 {
			s.Reset()
			return
		}
		all, _ := io.ReadAll(s)
		_, _ = s.Write(bytes.ToUpper(all))
		_ = s.Close()
	}, nil)
	p.join(t)
	s, _ := p.entry.Open(0)
	_, _ = s.Write([]byte("hello"))
	_ = s.CloseWrite()
	if got, err := io.ReadAll(s); string(got) != "HELLO" || err != nil {
		t.Fatalf("got %q, %v", got, err)
	}
	_ = s.Close()
	r, _ := p.entry.Open(1)
	if _, err := r.Read(make([]byte, 1)); !errors.Is(err, errReset) {
		t.Fatalf("reading a reset stream gave %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for p.entry.streamCount()+p.exit.streamCount() > 0 {
		if time.Now().After(deadline) {
			t.Fatalf("streams left behind: %d and %d", p.entry.streamCount(), p.exit.streamCount())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestDatagramsArriveOnce(t *testing.T) {
	var mu sync.Mutex
	got := map[byte]int{}
	p := newPair(t, nil, func(flow uint32, forward uint16, b []byte) {
		mu.Lock()
		defer mu.Unlock()
		if flow == 9 && forward == 3 && len(b) == 2 {
			got[b[0]]++
		}
	})
	p.join(t)
	quiet := p.join(t)
	p.entry.SendDatagram(9, 3, []byte{1, 1})
	time.Sleep(50 * time.Millisecond)
	quiet.silent.Store(true)
	for i := range byte(20) {
		p.entry.SendDatagram(9, 3, []byte{2 + i, 1})
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	for i := range byte(21) {
		if got[1+i] != 1 {
			t.Fatalf("datagram %d arrived %d times while one of two paths was silent: %v", i, got[1+i], got)
		}
	}
}

func TestEndMayArriveBeforeTheData(t *testing.T) {
	p := newPair(t, func(s *Stream) {
		time.Sleep(100 * time.Millisecond)
		echo(s)
	}, nil)
	p.join(t)
	roundTrip(t, p, noise(firstWindow+sendBuffer/2), nil)
}

// counted adds up what is written to a path.
type counted struct {
	wire
	n *atomic.Int64
}

func (c counted) Write(p []byte) (int, error) {
	c.n.Add(int64(len(p)))
	return c.wire.Write(p)
}

func TestOnePathStaysFreeOfDownloads(t *testing.T) {
	p := newPair(t, echo, nil)
	sent := make([]atomic.Int64, 3)
	for i := range sent {
		a, b := tcpPair(t)
		p.entry.Attach(uint32(i+1), rankHTTPS, counted{a, &sent[i]})
		p.exit.Attach(uint32(i+1), rankHTTPS, b)
	}
	const size = 32 << 20
	roundTrip(t, p, noise(size), nil)
	if quiet, rest := sent[0].Load(), sent[1].Load()+sent[2].Load(); quiet > size/8 || rest < size*7/8 {
		t.Fatalf("the quiet path carried %d bytes of a download and the others %d", quiet, rest)
	}
}

// packets joins two sessions with a link over a perfect line.
func (p *pair) packets(t *testing.T) (a, b *path) {
	t.Helper()
	ka, kb := testKeys()
	there, back := newLine(400, 0, 0), newLine(400, 0, 0)
	there.delay, back.delay = time.Millisecond, time.Millisecond
	p.next++
	a = p.entry.AttachLink(p.next, rankUDP, func(d func(byte, []byte), f func([]*frame)) *link { return newLink(ka, 0, there.send, d, f) })
	b = p.exit.AttachLink(p.next, rankUDP, func(d func(byte, []byte), f func([]*frame)) *link { return newLink(kb, 0, back.send, d, f) })
	there.join(func(x []byte) { b.link.Receive(x) })
	back.join(func(x []byte) { a.link.Receive(x) })
	return a, b
}

func levelOf(s *Session) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.level
}

func waitLevel(t *testing.T, s *Session, want int, within time.Duration) {
	t.Helper()
	for end := time.Now().Add(within); levelOf(s) != want; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("data goes over rank %d after %v, want %d", levelOf(s), within, want)
		}
	}
}

func TestBetterWayHasToProveItself(t *testing.T) {
	p := newPair(t, echo, nil)
	p.packets(t)
	first := p.join(t)
	waitLevel(t, p.entry, rankHTTPS, time.Second)
	_ = first.Close()
	waitLevel(t, p.entry, rankUDP, time.Second)

	quiet := p.join(t) // connects, passes a little and then nothing, as behind a filter that counts packets
	time.Sleep(50 * time.Millisecond)
	quiet.silent.Store(true)
	for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if levelOf(p.entry) != rankUDP {
			t.Fatal("data went back to a way that passes nothing")
		}
	}
	p.join(t)
	waitLevel(t, p.entry, rankHTTPS, 5*time.Second)
	roundTrip(t, p, noise(4<<20), nil)
}

// A filter that cuts each connection after a few packets lets every fresh one look good for a moment.
func TestFreshConnectionsDoNotHideAWayThatIsCut(t *testing.T) {
	p := newPair(t, echo, nil)
	p.packets(t)
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); {
		c := p.join(t)
		time.Sleep(200 * time.Millisecond)
		c.silent.Store(true)
		if levelOf(p.entry) == rankUDP {
			roundTrip(t, p, noise(1<<20), nil)
			return
		}
	}
	t.Fatal("data stayed on connections that all go silent")
}

// crawling is an end with a full send buffer, whose data trickles once slow is set without ever falling silent.
type crawling struct {
	net.Conn
	buffer chan []byte
}

func newCrawling(conn net.Conn, slow *atomic.Bool) crawling {
	c := crawling{conn, make(chan []byte, 32)}
	go func() {
		for b := range c.buffer {
			for piece := range slices.Chunk(b, 4<<10) {
				if slow.Load() {
					time.Sleep(4 * time.Second / 60)
				}
				if _, err := conn.Write(piece); err != nil {
					return
				}
			}
		}
	}()
	return c
}

func (c crawling) Write(p []byte) (int, error) {
	select {
	case c.buffer <- bytes.Clone(p):
		return len(p), nil
	case <-time.After(20 * time.Second):
		return 0, errClosed
	}
}

// The word that a crawling connection is replaced crawls along on it, so what it holds must not wait for that.
func TestDataLeavesACrawlingPathBeforeItIsLetGo(t *testing.T) {
	p := newPair(t, echo, nil)
	slow := new(atomic.Bool)
	for id := uint32(1); id <= 4; id++ {
		a, b := tcpPair(t)
		p.entry.Attach(id, rankHTTPS, a)
		if id == 2 {
			p.exit.Attach(id, rankHTTPS, newCrawling(b, slow))
		} else {
			p.exit.Attach(id, rankHTTPS, b)
		}
	}
	roundTrip(t, p, noise(8<<20), nil)
	slow.Store(true)
	begin := time.Now()
	roundTrip(t, p, noise(24<<20), nil)
	if d := time.Since(begin); d > 5*time.Second {
		t.Fatalf("one crawling path of 4 held the data up for %v", d)
	}
}
