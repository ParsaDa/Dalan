package dalan

import (
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func needRaw(t *testing.T) {
	t.Helper()
	if err := RawProbe(); err != nil {
		t.Skip("raw packets need root:", err)
	}
}

func (e *ends) withRaw(t *testing.T, flags string) {
	t.Helper()
	first := freeRange(t, 16)
	for _, c := range []*Config{&e.entry, &e.exit} {
		c.RawPorts, c.RawFlags = fmt.Sprintf("%d-%d", first, first+15), flags
	}
}

func TestRawPacketsAlone(t *testing.T) {
	needRaw(t)
	for _, flags := range []string{"", "A", "mixed"} {
		t.Run("flags "+flags, func(t *testing.T) {
			e := newEnds(t, 1)
			e.withRaw(t, flags)
			e.entry.Paths, e.exit.Paths = []string{pathRaw}, []string{pathRaw}
			start(t, e.entry)
			start(t, e.exit)
			echoes(t, dialUser(t, e.user), noise(8<<20), nil)
			if n := e.gate.opened(); n != 0 {
				t.Fatalf("%d HTTPS connections were made", n)
			}
		})
	}
}

// A filter that sees the kernel answer with a reset, or a connection open, knows that something is there.
func TestTheKernelAnswersNothingOnARawPort(t *testing.T) {
	needRaw(t)
	first := freeRange(t, 8)
	took := make(chan string, 16)
	p, err := openRaws(t.Context(), "127.0.0.1", first, 4, 0, false, func(b []byte, _ netip.AddrPort, _ int) bool {
		took <- string(b)
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", first), 300*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("a stranger could open a connection")
	} else if strings.Contains(err.Error(), "refused") {
		t.Fatal("the kernel answered a stranger with a reset")
	}

	answers := make(chan []byte, 16)
	far, err := openRaws(t.Context(), "127.0.0.1", first+4, 1, 0, true, func(b []byte, _ netip.AddrPort, _ int) bool {
		answers <- b
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	defer far.Close()
	resets := tcpFlags(t, 0x04, first)
	far.sendAny([]byte("no greeting"), netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(first)), anyPort)
	select {
	case got := <-took:
		if got != "no greeting" {
			t.Fatalf("%q arrived", got)
		}
	case <-time.After(time.Second):
		t.Fatal("a raw packet did not arrive")
	}
	select {
	case <-resets:
		t.Fatal("the kernel answered a raw packet with a reset")
	case b := <-answers:
		t.Fatalf("a stranger got the answer %x", b)
	case <-time.After(200 * time.Millisecond):
	}
}

// tcpFlags tells about each packet that carries these flags and leaves a local port.
func tcpFlags(t *testing.T, flags byte, port int) <-chan struct{} {
	t.Helper()
	c, err := net.ListenPacket("ip4:tcp", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	out := make(chan struct{}, 16)
	go func() {
		b := make([]byte, 2048)
		for {
			n, _, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			if n >= 20 && int(b[0])<<8|int(b[1]) == port && b[13]&flags != 0 {
				out <- struct{}{}
			}
		}
	}()
	return out
}

func TestRawPacketsGoOnWhenHTTPSFreezes(t *testing.T) {
	needRaw(t)
	e := newEnds(t, 2)
	e.withRaw(t, "")
	e.entry.Status = t.TempDir() + "/entry"
	start(t, e.entry)
	start(t, e.exit)
	waitStatus(t, e.entry.Status, uses(pathHTTPS))
	e.gate.up.Store(true)
	e.gate.down.Store(true)
	echoes(t, dialUser(t, e.user), noise(4<<20), nil)
	waitStatus(t, e.entry.Status, uses(pathRaw))
	got := tested(t, e.entry.Status, e.entry.Status)[0]
	if got[pathRaw].State != TestWorks {
		t.Fatalf("the test of raw packets says %+v", got[pathRaw])
	}
}

func TestRawConfigRejects(t *testing.T) {
	c := Config{Secret: testSecret, Dial: "192.0.2.1:443", Domain: testDomain, Connections: 8, Forwards: []Forward{{Target: "127.0.0.1:80"}}}
	c.RawPorts, c.RawFlags = "20480-20543", "mixed"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	for ports, flags := range map[string]string{"20480-20544": "", "20480": "PA", "20480-20490": "S"} {
		c.RawPorts, c.RawFlags = ports, flags
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "raw") {
			t.Errorf("ports %s with flags %q gave %v", ports, flags, err)
		}
	}
}
