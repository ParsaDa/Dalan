package dalan

import (
	"bytes"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// line is a simulated route: a speed limit with a queue, a delay, loss and jitter.
type line struct {
	mbit   float64
	delay  time.Duration
	jitter time.Duration
	loss   float64
	queue  time.Duration
	to     func([]byte)

	mu   sync.Mutex
	free time.Time
}

func (w *line) send(b []byte) {
	w.mu.Lock()
	now := time.Now()
	start := later(w.free, now)
	if start.Sub(now) > w.queue || rand.Float64() < w.loss {
		w.mu.Unlock()
		return
	}
	w.free = start.Add(time.Duration(float64(len(b)) * 8 / w.mbit * float64(time.Microsecond)))
	at := w.free.Sub(now) + w.delay
	if w.jitter > 0 {
		at += rand.N(w.jitter)
	}
	to := w.to
	w.mu.Unlock()
	if to != nil {
		time.AfterFunc(at, func() { to(b) })
	}
}

func (w *line) join(to func([]byte)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.to = to
}

func testKeys() (a, b linkKeys) {
	x, y := [32]byte{1}, [32]byte{2}
	return newLinkKeys(x, y), newLinkKeys(y, x)
}

func newLine(mbit, loss float64, jitter time.Duration) *line {
	return &line{mbit: mbit, delay: 20 * time.Millisecond, jitter: jitter, loss: loss, queue: 60 * time.Millisecond}
}

func TestLinkDeliversOverABadLine(t *testing.T) {
	ka, kb := testKeys()
	there, back := newLine(50, 0.15, 20*time.Millisecond), newLine(50, 0.15, 20*time.Millisecond)
	const records = 400
	var mu sync.Mutex
	got := map[byte]map[int]int{}
	all := make(chan struct{})
	var confirmed atomic.Int64
	want := noise(9000)
	rx := newLink(kb, 40*time.Millisecond, back.send, func(kind byte, body []byte) {
		mu.Lock()
		defer mu.Unlock()
		no := int(body[0])<<8 | int(body[1])
		if !bytes.Equal(body[2:], want) {
			t.Errorf("record %d arrived damaged", no)
		}
		if got[kind] == nil {
			got[kind] = map[int]int{}
		}
		if got[kind][no]++; len(got[recData]) == records {
			select {
			case <-all:
			default:
				close(all)
			}
		}
	}, func([]*frame) {})
	tx := newLink(ka, 40*time.Millisecond, there.send, func(byte, []byte) {}, func(f []*frame) { confirmed.Add(int64(len(f))) })
	there.join(func(b []byte) { rx.Receive(b); rx.Receive(b) })
	back.join(func(b []byte) { tx.Receive(b) })
	defer tx.Close()
	defer rx.Close()
	for i := range records {
		b := seal(append(append(record(recData, 0), byte(i>>8), byte(i)), want...))
		if err := tx.Write([]outgoing{{&frame{buf: b}, b}}); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-all:
	case <-time.After(20 * time.Second):
		t.Fatalf("%d of %d records arrived", len(got[recData]), records)
	}
	last := time.Now()
	for confirmed.Load() < records && time.Since(last) < 3*time.Second {
		time.Sleep(time.Millisecond)
	}
	t.Logf("the last confirmation took %v", time.Since(last))
	mu.Lock()
	defer mu.Unlock()
	for no, n := range got[recData] {
		if n != 1 {
			t.Fatalf("record %d was delivered %d times", no, n)
		}
	}
	if n := confirmed.Load(); n != records {
		t.Fatalf("%d of %d records were confirmed", n, records)
	}
}

// speedOver measures a link on a line of 100 Mbit/s with 3 % loss.
func speedOver(t *testing.T, limit float64) float64 {
	t.Helper()
	ka, kb := testKeys()
	there, back := newLine(100, 0.03, 0), newLine(100, 0.03, 0)
	var arrived atomic.Int64
	rx := newLink(kb, 40*time.Millisecond, back.send, func(_ byte, b []byte) { arrived.Add(int64(len(b))) }, func([]*frame) {})
	tx := newLink(ka, 40*time.Millisecond, there.send, func(byte, []byte) {}, func([]*frame) {})
	tx.atMost(limit * 1e6 / 8)
	there.join(func(b []byte) { rx.Receive(b) })
	back.join(func(b []byte) { tx.Receive(b) })
	defer rx.Close()
	go func() {
		for {
			b := seal(append(record(recData, 0), make([]byte, maxChunk)...))
			if tx.Write([]outgoing{{&frame{buf: b}, b}}) != nil {
				return
			}
		}
	}()
	time.Sleep(time.Second)
	before := arrived.Load()
	time.Sleep(3 * time.Second)
	mbit := float64(arrived.Load()-before) * 8 / 3e6
	_ = tx.Close()
	t.Logf("%.1f Mbit/s", mbit)
	return mbit
}

func TestLinkSpeedOnALossyLine(t *testing.T) {
	if mbit := speedOver(t, 0); mbit < 60 {
		t.Fatalf("%.1f Mbit/s on a line of 100 with 3%% loss", mbit)
	}
}

func TestSpeedLimitHolds(t *testing.T) {
	if mbit := speedOver(t, 20); mbit < 15 || mbit > 20 {
		t.Fatalf("%.1f Mbit/s with a limit of 20", mbit)
	}
}

func TestLoneLostPacketIsRepeatedSoon(t *testing.T) {
	ka, kb := testKeys()
	got := make(chan struct{}, 1)
	rx := newLink(kb, 20*time.Millisecond, func([]byte) {}, func(byte, []byte) { got <- struct{}{} }, func([]*frame) {})
	defer rx.Close()
	var sent atomic.Int32
	tx := newLink(ka, 20*time.Millisecond, func(b []byte) {
		if sent.Add(1) > 1 {
			rx.Receive(b)
		}
	}, func(byte, []byte) {}, func([]*frame) {})
	defer tx.Close()
	time.Sleep(50 * time.Millisecond) // the link has looked for losses and found nothing under way
	b := seal(append(record(recData, 0), 1))
	_ = tx.Write([]outgoing{{&frame{buf: b}, b}})
	select {
	case <-got:
	case <-time.After(400 * time.Millisecond):
		t.Fatal("a lost packet with nothing after it was not repeated within 400 ms")
	}
}

func TestPauseKeepsTheSpeed(t *testing.T) {
	r := rate{srtt: 50 * time.Millisecond}
	now := time.Now()
	busy := func(rounds, packets int) {
		for range rounds {
			var last departure
			for i := range packets {
				last = r.depart(now.Add(time.Duration(i)*50*time.Millisecond/time.Duration(packets)), packetSize)
			}
			now = now.Add(100 * time.Millisecond)
			r.arrive(now, last, packets*packetSize, packets*packetSize, 0)
		}
	}
	busy(20, 1000)
	fast := r.bandwidth()
	for range 100 { // pings only
		r.idle()
		busy(1, 1)
	}
	if got := r.bandwidth(); got < fast/2 {
		t.Fatalf("after a pause the line is taken for %.0f bytes a second, it was %.0f", got, fast)
	}
}

func TestLinkRefusesForeignPackets(t *testing.T) {
	ka, kb := testKeys()
	l := newLink(kb, 0, func([]byte) {}, func(byte, []byte) { t.Error("a foreign packet was delivered") }, func([]*frame) {})
	defer l.Close()
	good := ka.pack(7, []byte{0, 0})
	if !l.Receive(bytes.Clone(good)) {
		t.Fatal("a packet of the other end was refused")
	}
	bad := bytes.Clone(good)
	bad[len(bad)-1] ^= 1
	other := newLinkKeys([32]byte{9}, [32]byte{8}).pack(1, []byte{0})
	for name, b := range map[string][]byte{"changed": bad, "another key": other, "short": good[:20], "random": noise(500)} {
		if l.Receive(b) {
			t.Errorf("%s: accepted", name)
		}
	}
	if x, y := ka.pack(1, make([]byte, 40)), ka.pack(2, make([]byte, 40)); bytes.Equal(x[:6], y[:6]) {
		t.Errorf("two packets begin alike: %x %x", x[:8], y[:8])
	}
}
