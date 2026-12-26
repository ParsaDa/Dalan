package sitecheck

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

// farConn delays what arrives, as a server some distance away would.
type farConn struct {
	net.Conn
	arrivals chan arrival
	rest     []byte
}

type arrival struct {
	at   time.Time
	data []byte
	err  error
}

func far(conn net.Conn, trip time.Duration) net.Conn {
	f := &farConn{Conn: conn, arrivals: make(chan arrival, 1024)}
	go func() {
		for {
			buf := make([]byte, 16<<10)
			n, err := conn.Read(buf)
			f.arrivals <- arrival{time.Now().Add(trip), buf[:n], err}
			if err != nil {
				return
			}
		}
	}()
	return f
}

func (f *farConn) Read(p []byte) (int, error) {
	if len(f.rest) == 0 {
		a := <-f.arrivals
		time.Sleep(time.Until(a.at))
		if len(a.data) == 0 {
			return 0, a.err
		}
		f.rest = a.data
	}
	n := copy(p, f.rest)
	f.rest = f.rest[n:]
	return n, nil
}

func TestPingIsTheRoundTripAndNotTheTimeThePageTakes(t *testing.T) {
	const trip = 40 * time.Millisecond
	slow := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(300 * time.Millisecond) })
	for name, h2 := range map[string]bool{"http/1.1": false, "http/2": true} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewUnstartedServer(slow)
			server.EnableHTTP2 = h2
			if h2 {
				server.StartTLS()
			} else {
				server.Start()
			}
			defer server.Close()
			u, _ := url.Parse(server.URL)
			dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
				conn, err := (&net.Dialer{}).DialContext(ctx, network, addr)
				if err != nil {
					return nil, err
				}
				return far(conn, trip), nil
			}
			var trips []time.Duration
			if h2 {
				conn, err := dial(t.Context(), "tcp", u.Host)
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				client := tlsTo(t, conn, server)
				trips = http2Pings(t.Context(), client, 3)
			} else {
				trips = roundTrips(t.Context(), dial, u, 3)
			}
			if len(trips) != 3 {
				t.Fatalf("%d round trips, want 3", len(trips))
			}
			if ms := middle(trips); ms < 40 || ms > 120 {
				t.Fatalf("ping = %v ms, want about 40 and far below the page's 300", ms)
			}
		})
	}
}

func tlsTo(t *testing.T, conn net.Conn, server *httptest.Server) net.Conn {
	t.Helper()
	config := server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	config.ServerName, config.NextProtos = "example.com", []string{"h2"}
	secure := tls.Client(conn, config)
	if err := secure.HandshakeContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	return secure
}

func TestSpreadIsTheMeanStepBetweenRoundTrips(t *testing.T) {
	trips := []time.Duration{50 * time.Millisecond, 60 * time.Millisecond, 40 * time.Millisecond}
	if got := spread(trips); got != 15 {
		t.Errorf("spread = %v, want 15", got)
	}
}
