package dalan

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"
)

func TestPairsAreNotReused(t *testing.T) {
	const local, remote, hop = 12, 30, 5
	w := newWalk(local, remote, hop)
	seen := map[[2]int]int{}
	for range local * remote * hop {
		i, j := w.next()
		seen[[2]int{i, j}]++
	}
	if len(seen) != local*remote {
		t.Fatalf("%d of %d pairs were used", len(seen), local*remote)
	}
	for p, n := range seen {
		if n != hop {
			t.Fatalf("pair %v carried %d packets, not %d, before all others had their turn", p, n, hop)
		}
	}
}

// freeRange finds ports nobody uses; count of them in a row.
func freeRange(t *testing.T, count int) int {
	t.Helper()
	for first := 24000; first < 60000; first += count {
		p, err := openPorts(context.Background(), "127.0.0.1", first, count, func([]byte, netip.AddrPort, int) bool { return true })
		if err != nil {
			continue
		}
		p.Close()
		if len(p.socks) == count {
			return first
		}
	}
	t.Fatal("no free range")
	return 0
}

func TestBusyPortIsSkipped(t *testing.T) {
	first := freeRange(t, 8)
	busy, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: first + 3})
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	p, err := openPorts(context.Background(), "127.0.0.1", first, 8, func([]byte, netip.AddrPort, int) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	told, ok := readPortSet(p.set.bytes())
	if list := told.list(); !ok || len(list) != 7 || list[3] != uint16(first+4) {
		t.Fatalf("the other end is told to use %v of a range from %d with port %d busy", list, first, first+3)
	}
}

func TestGreeting(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := freeRange(t, 16)
	var joined atomic.Int32
	u, err := newAnswerer(func(take taker) (wires, error) { return openPorts(ctx, "127.0.0.1", first, 16, take) })
	if err != nil {
		t.Fatal(err)
	}
	defer u.own.Close()
	u.enter(&greeter{testSecret, 4, func(h hello) bool { return h.First }, func(*linkSet, *newRoute, []byte) { joined.Add(1) }})
	d, err := newDialler(testSecret, 4, func(take taker) (wires, error) {
		return openPorts(ctx, "", freeRange(t, 64), 64, take)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer d.own.Close()
	r, err := d.greet(ctx, "127.0.0.1", first, 16, hello{Session: [16]byte{4}, Path: 9, First: true})
	if err != nil {
		t.Fatal(err)
	}
	if joined.Load() != 0 {
		t.Fatal("a greeting alone made a path")
	}
	r.send(r.keys.pack(1, []byte{0}))
	for range 200 {
		if joined.Load() == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if joined.Load() != 1 {
		t.Fatal("the first packet did not make a path")
	}
	if _, err := d.greet(ctx, "127.0.0.1", first, 16, hello{Session: [16]byte{4}}); !errors.Is(err, errSessionGone) {
		t.Fatalf("a session nobody knows gave %v", err)
	}

	both := make(chan error, 8)
	for i := range cap(both) { // a way is tested while the tunnel goes on trying it
		go func() {
			_, err := d.greet(ctx, "127.0.0.1", first, 16, hello{Session: [16]byte{4}, Path: uint32(20 + i), First: true})
			both <- err
		}()
	}
	for range cap(both) {
		if err := <-both; err != nil {
			t.Fatalf("one of several greetings at once failed: %v", err)
		}
	}

	stranger, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer stranger.Close()
	answered := func(b []byte) bool {
		_, _ = stranger.WriteToUDP(b, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: first})
		_ = stranger.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
		_, err := stranger.Read(make([]byte, 2048))
		return err == nil
	}
	h := hello{Session: [16]byte{4}, Path: 1, First: true}
	plain := append(append(bytes.Repeat([]byte{9}, 32), h.bytes()...), d.own.open().bytes()...)
	good := sealGreeting(testSecret, newSalt(), nil, "dalan hello", plain)
	if !answered(good) {
		t.Fatal("a right greeting got no answer")
	}
	if answered(good) {
		t.Fatal("a recorded greeting was answered again")
	}
	if answered(sealGreeting("another secret, just as long", newSalt(), nil, "dalan hello", plain)) {
		t.Fatal("a greeting with another secret was answered")
	}
}
