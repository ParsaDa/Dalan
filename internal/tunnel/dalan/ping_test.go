package dalan

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"
)

func needPing(t *testing.T) {
	t.Helper()
	c, err := net.ListenPacket("ip4:icmp", "127.0.0.1")
	if err != nil {
		t.Skip("raw sockets need root:", err)
	}
	_ = c.Close()
}

func (e *ends) withPing() { e.entry.PingMbit, e.exit.PingMbit = 200, 200 }

func TestPingAlone(t *testing.T) {
	needPing(t)
	e := newEnds(t, 1)
	e.withPing()
	e.entry.Paths, e.exit.Paths = []string{pathPing}, []string{pathPing}
	start(t, e.entry)
	start(t, e.exit)
	echoes(t, dialUser(t, e.user), noise(8<<20), nil)
	if n := e.gate.opened(); n != 0 {
		t.Fatalf("%d HTTPS connections were made", n)
	}
}

func TestStrangersPingChangesNothing(t *testing.T) {
	needPing(t)
	peer, stranger := netip.MustParseAddr("127.0.0.2"), netip.MustParseAddr("127.0.0.3")
	seen := make(chan netip.Addr, 16)
	p, err := openPings(context.Background(), "", false, func(b []byte, from netip.AddrPort, _ int) bool {
		if from.Addr() == peer || from.Addr() == stranger {
			seen <- from.Addr()
		}
		return string(b) == "ours"
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for from, text := range map[netip.Addr]string{peer: "ours", stranger: "abcdefgh"} {
		c, err := net.ListenPacket("ip4:icmp", from.String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		m := append([]byte{echoRequest, 0, 0, 0, 0x12, 0x34, 0, 7}, text...)
		sum := checksum(m)
		m[2], m[3] = byte(sum>>8), byte(sum)
		if _, err := c.WriteTo(m, &net.IPAddr{IP: net.IPv4(127, 0, 0, 1)}); err != nil {
			t.Fatal(err)
		}
		select {
		case <-seen:
		case <-time.After(time.Second):
			t.Fatal("a ping did not arrive")
		}
	}
	time.Sleep(20 * time.Millisecond)
	if e, ok := p.next(peer); !ok || e.id != 0x1234 || e.seq != 7 {
		t.Fatalf("replies to the other end carry id %x number %d (%v), not those of its request", e.id, e.seq, ok)
	}
	if _, ok := p.next(stranger); ok {
		t.Fatal("a stranger's ping made a place to send to")
	}
}
