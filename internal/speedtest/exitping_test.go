package speedtest

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
)

// farDial hands on every byte trip later without slowing the ones behind it, as distance does.
func farDial(trip time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		far, err := (&net.Dialer{}).DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		near, inner := net.Pipe()
		type part struct {
			at   time.Time
			data []byte
		}
		parts := make(chan part, 1024)
		go func() {
			defer close(parts)
			for {
				b := make([]byte, 4096)
				n, err := inner.Read(b)
				if err != nil {
					return
				}
				parts <- part{time.Now().Add(trip), b[:n]}
			}
		}()
		go func() {
			defer far.Close()
			for p := range parts {
				time.Sleep(time.Until(p.at))
				_, _ = far.Write(p.data)
			}
		}()
		go func() { _, _ = io.Copy(inner, far); _ = inner.Close() }()
		return near, nil
	}
}

func allowLoopback(t *testing.T) {
	t.Helper()
	if _, err := gameping.Ping(t.Context(), []netip.Addr{netip.MustParseAddr("127.0.0.1")}, 1, time.Millisecond, func(gameping.Trip) {}); err != nil {
		t.Skipf("this machine allows no ping: %v", err)
	}
	old := Pingable
	Pingable = func(a netip.Addr) bool { return a.IsLoopback() || old(a) }
	t.Cleanup(func() { Pingable = old })
}

func TestPingThroughAddsTheWayOverTheTunnel(t *testing.T) {
	allowLoopback(t)
	addr := startResponder(t)
	const way = 3 * minExitGap
	var trips []gameping.Trip
	start := time.Now()
	target, err := PingThrough(t.Context(), farDial(way), addr, []netip.Addr{netip.MustParseAddr("127.0.0.3")}, 20, minExitGap, func(tr gameping.Trip) { trips = append(trips, tr) })
	if err != nil || target != "127.0.0.3" {
		t.Fatalf("PingThrough = %q, %v; want 127.0.0.3", target, err)
	}
	if took := time.Since(start); took > 6*time.Second {
		t.Errorf("20 echoes took %s: each waited for the one before", took)
	}
	if len(trips) != 20 {
		t.Fatalf("%d echoes, want 20", len(trips))
	}
	for _, tr := range trips {
		if tr.Lost || tr.WayMs < 300 || tr.WayMs > 400 || tr.Ms <= tr.WayMs || tr.Ms > tr.WayMs+50 {
			t.Errorf("echo = %+v, want the 300 ms over the tunnel plus a local ping", tr)
		}
	}
}

func TestEchoesAreLostWhileTheTunnelIsDownAndComeBackWithIt(t *testing.T) {
	allowLoopback(t)
	addr := startResponder(t)
	var (
		mu       sync.Mutex
		sessions []net.Conn
		down     bool
	)
	dial := func(ctx context.Context, network, a string) (net.Conn, error) {
		mu.Lock()
		defer mu.Unlock()
		if down {
			return nil, errors.New("the tunnel is down")
		}
		conn, err := (&net.Dialer{}).DialContext(ctx, network, a)
		sessions = append(sessions, conn)
		return conn, err
	}
	var trips []gameping.Trip
	_, err := PingThrough(t.Context(), dial, addr, []netip.Addr{netip.MustParseAddr("127.0.0.1")}, 30, minExitGap, func(tr gameping.Trip) {
		trips = append(trips, tr)
		mu.Lock()
		defer mu.Unlock()
		switch len(trips) {
		case 5:
			down = true
			_ = sessions[0].Close()
		case 12:
			down = false
		}
	})
	if err != nil || len(trips) != 30 {
		t.Fatalf("%d echoes (%v), want 30", len(trips), err)
	}
	lost := 0
	for _, tr := range trips {
		if tr.Lost {
			lost++
		}
	}
	if trips[0].Lost || trips[29].Lost || lost < 5 || lost > 24 {
		t.Errorf("%d lost, first %+v, last %+v; want losses only while the tunnel was down", lost, trips[0], trips[29])
	}
}

func TestExitServerPingsOnlyPublicAddresses(t *testing.T) {
	addr := startResponder(t)
	for _, private := range []string{"127.0.0.1", "10.1.2.3", "169.254.169.254", "100.64.0.1", "224.0.0.1"} {
		_, err := PingThrough(t.Context(), nil, addr, []netip.Addr{netip.MustParseAddr(private)}, 1, minExitGap, func(gameping.Trip) { t.Error("an echo came back") })
		if err == nil || !strings.Contains(err.Error(), "is not a public address") {
			t.Errorf("%s: err = %v, want it refused", private, err)
		}
	}
}

func TestAnOlderExitServerIsNamedAsTheReason(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				if cmd := make([]byte, 1); mustRead(conn, cmd) && cmd[0] == linkPing {
					_, _ = io.Copy(conn, conn)
				}
			}()
		}
	}()
	_, err = PingThrough(t.Context(), nil, ln.Addr().String(), []netip.Addr{netip.MustParseAddr("8.8.8.8")}, 1, minExitGap, func(gameping.Trip) {})
	if !errors.Is(err, ErrExitTooOld) {
		t.Fatalf("err = %v, want ErrExitTooOld", err)
	}
}

func mustRead(conn net.Conn, b []byte) bool {
	_, err := io.ReadFull(conn, b)
	return err == nil
}
