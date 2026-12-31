package dalan

import (
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// fullLine is one direction of a connection through a full internet line: bytes per second, a delay, and a router
// that queues up to room bytes instead of dropping any.
type fullLine struct {
	net.Conn
	mu    sync.Mutex
	speed float64
	delay time.Duration
	room  int
	free  time.Time // when the line has sent all it was given
	queue chan parcel
}

type parcel struct {
	b  []byte
	at time.Time
}

func newFullLine(c net.Conn, speed float64, delay time.Duration, room int) *fullLine {
	l := &fullLine{Conn: c, speed: speed, delay: delay, room: room, queue: make(chan parcel, 1<<16)}
	go func() {
		for p := range l.queue {
			time.Sleep(time.Until(p.at))
			if _, err := l.Conn.Write(p.b); err != nil {
				return
			}
		}
	}()
	return l
}

func (l *fullLine) Write(p []byte) (int, error) {
	for at := 0; at < len(p); at += 16 << 10 {
		piece := append([]byte(nil), p[at:min(at+16<<10, len(p))]...)
		l.mu.Lock()
		now := time.Now()
		if l.free.Before(now) {
			l.free = now
		}
		l.free = l.free.Add(time.Duration(float64(len(piece)) / l.speed * float64(time.Second)))
		due, wait := l.free.Add(l.delay), l.free.Sub(now)-time.Duration(float64(l.room)/l.speed*float64(time.Second))
		l.mu.Unlock()
		l.queue <- parcel{piece, due}
		time.Sleep(wait)
	}
	return len(p), nil
}

func (l *fullLine) become(delay time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.delay = delay
}

// overLine downloads over a line of 20 MB/s, 40 ms and half a second of queue, and returns a way to measure how
// fast that goes and how long a click waits meanwhile.
func overLine(t *testing.T) (l *fullLine, measure func(time.Duration) (mb float64, click time.Duration)) {
	t.Helper()
	const speed, delay = 20 << 20, 20 * time.Millisecond
	p := newPair(t, func(s *Stream) {
		kind := make([]byte, 1)
		for {
			if _, err := io.ReadFull(s, kind); err != nil {
				return
			}
			if kind[0] == 'd' {
				junk := make([]byte, 64<<10)
				for {
					if _, err := s.Write(junk); err != nil {
						return
					}
				}
			}
			if _, err := s.Write(kind); err != nil {
				return
			}
		}
	}, nil)
	a, b := tcpPair(t)
	l = newFullLine(b.Conn, speed, delay, speed/2)
	b.Conn = l
	a.Conn = newFullLine(a.Conn, speed, delay, speed/2)
	p.entry.Attach(1, rankHTTPS, a)
	p.exit.Attach(1, rankHTTPS, b)
	open := func(kind byte) *Stream {
		s, err := p.entry.Open(0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Write([]byte{kind}); err != nil {
			t.Fatal(err)
		}
		return s
	}
	var mu sync.Mutex
	got := 0
	for range 4 {
		s := open('d')
		go func() {
			buf := make([]byte, 256<<10)
			for {
				n, err := s.Read(buf)
				mu.Lock()
				got += n
				mu.Unlock()
				if err != nil {
					return
				}
			}
		}()
	}
	clicks := open('c')
	one := make([]byte, 1)
	if _, err := io.ReadFull(clicks, one); err != nil {
		t.Fatal(err)
	}
	return l, func(d time.Duration) (float64, time.Duration) {
		mu.Lock()
		before := got
		mu.Unlock()
		start, waits := time.Now(), []time.Duration{}
		for time.Since(start) < d {
			at := time.Now()
			if _, err := clicks.Write([]byte{'c'}); err != nil {
				t.Fatal(err)
			}
			if _, err := io.ReadFull(clicks, one); err != nil {
				t.Fatal(err)
			}
			waits = append(waits, time.Since(at))
			time.Sleep(20 * time.Millisecond)
		}
		mu.Lock()
		defer mu.Unlock()
		var sum time.Duration
		for _, w := range waits {
			sum += w
		}
		return float64(got-before) / time.Since(start).Seconds() / (1 << 20), sum / time.Duration(len(waits))
	}
}

func TestDownloadsLeaveNoQueueForOthersToWaitIn(t *testing.T) {
	_, measure := overLine(t)
	measure(3 * time.Second)
	mb, click := measure(2 * time.Second)
	t.Logf("%.1f MB/s, a click takes %v", mb, click)
	if click > 90*time.Millisecond {
		t.Errorf("a click takes %v on a line of 40ms, whose queue holds 500ms", click)
	}
	if mb < 17 {
		t.Errorf("downloads run at %.1f MB/s on a line of 20", mb)
	}
}

func TestALineThatGotLongerKeepsItsSpeed(t *testing.T) {
	l, measure := overLine(t)
	measure(2 * time.Second)
	l.become(100 * time.Millisecond) // the other route is longer, and holding back cannot change that
	measure(6 * time.Second)
	if mb, click := measure(2 * time.Second); mb < 15 {
		t.Errorf("downloads run at %.1f MB/s on a line of 20 after its delay grew, a click takes %v", mb, click)
	}
}
