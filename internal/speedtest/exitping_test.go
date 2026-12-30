package speedtest

import (
	"context"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
)

// slowConn holds every write back, as the way to the exit server would.
type slowConn struct {
	net.Conn
	delay time.Duration
}

func (c slowConn) Write(b []byte) (int, error) {
	time.Sleep(c.delay)
	return c.Conn.Write(b)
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
	const way = 30 * time.Millisecond
	dial := func(ctx context.Context, network, a string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, a)
		return slowConn{conn, way}, err
	}
	var trips []gameping.Trip
	target, err := PingThrough(t.Context(), dial, addr, []netip.Addr{netip.MustParseAddr("127.0.0.3")}, 4, minExitGap, func(tr gameping.Trip) { trips = append(trips, tr) })
	if err != nil || target != "127.0.0.3" {
		t.Fatalf("PingThrough = %q, %v; want 127.0.0.3", target, err)
	}
	if len(trips) != 4 {
		t.Fatalf("%d echoes, want 4", len(trips))
	}
	for _, tr := range trips {
		if tr.Lost || tr.Ms < 30 || tr.Ms > 90 {
			t.Errorf("echo = %+v, want the 30 ms over the tunnel plus a local ping", tr)
		}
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
