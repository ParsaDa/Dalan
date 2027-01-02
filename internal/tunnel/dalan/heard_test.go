package dalan

import (
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestAnswersGoOnlyToPairsThatWereHeard(t *testing.T) {
	h := newHeard(2)
	if _, ok := h.next(); ok {
		t.Fatal("there was a pair before anything came")
	}
	a := place{netip.MustParseAddrPort("10.0.0.1:1000"), 3}
	b := place{netip.MustParseAddrPort("10.0.0.1:2000"), 4}
	h.hear(a.to, a.via)
	h.hear(b.to, b.via)
	var got []place
	for range 6 {
		p, _ := h.next()
		got = append(got, p)
	}
	if got[0] != b || got[1] != b || got[2] != a || got[3] != a {
		t.Fatalf("each pair had two answers to give, the last one heard first, but they went to %v", got)
	}
	if got[4] == got[5] {
		t.Fatalf("with no answers left the pairs do not take turns: %v", got[4:])
	}
	h.hear(a.to, a.via)
	if p, _ := h.next(); p != a {
		t.Fatalf("a pair that was heard again is not used first: %v", p)
	}

	h.mu.Lock()
	h.known[a].at = time.Now().Add(-2 * heardFresh)
	h.swept = time.Time{}
	h.mu.Unlock()
	h.hear(b.to, b.via)
	for range 8 {
		if p, _ := h.next(); p != b {
			t.Fatalf("a pair that went silent is still used: %v", p)
		}
	}
}

// natUDP passes packets from 127.0.0.2 on to the same port of 127.0.0.1. Like a real NAT it lets an answer in only
// on a pair of ports that a packet went out on.
func natUDP(t *testing.T, first, count int) {
	t.Helper()
	var mu sync.Mutex
	var open []net.Conn
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range open {
			_ = c.Close()
		}
	})
	for port := first; port < first+count; port++ {
		in, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2), Port: port})
		if err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		open = append(open, in)
		mu.Unlock()
		go func() {
			out := map[netip.AddrPort]net.Conn{}
			b := make([]byte, 2048)
			for {
				n, from, err := in.ReadFromUDPAddrPort(b)
				if err != nil {
					return
				}
				c := out[from]
				if c == nil {
					c, err = net.DialUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 3)}, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
					if err != nil {
						continue
					}
					mu.Lock()
					open = append(open, c)
					mu.Unlock()
					out[from] = c
					go func() {
						b := make([]byte, 2048)
						for {
							n, err := c.Read(b)
							if err != nil {
								return
							}
							_, _ = in.WriteToUDPAddrPort(b[:n], from)
						}
					}()
				}
				_, _ = c.Write(b[:n])
			}
		}()
	}
}

func TestUDPReachesAServerBehindANAT(t *testing.T) {
	e := newEnds(t, 1)
	e.withUDP(t)
	first, count, _ := e.entry.udpRange()
	natUDP(t, first, count)
	e.entry.Paths, e.exit.Paths = []string{pathUDP}, []string{pathUDP}
	e.exit.Dial = "127.0.0.2:1"
	start(t, e.entry)
	start(t, e.exit)
	echoes(t, dialUser(t, e.user), noise(8<<20), nil)
}

func TestStatusSaysWhyAWayIsClosed(t *testing.T) {
	e := newEnds(t, 1)
	e.exit.Dial = freePort(t, "tcp") // nobody answers there
	e.exit.Status = filepath.Join(t.TempDir(), "exit")
	start(t, e.exit)
	st := waitStatus(t, e.exit.Status, func(s *DalanStatus) bool { return s.Ways[0].Error != "" })
	if w := st.Ways[0]; w.Way != pathHTTPS || !strings.Contains(w.Error, "refused") {
		t.Fatalf("a refused connection is reported as %+v", w)
	}
}
