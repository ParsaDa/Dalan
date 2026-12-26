package sitecheck

import (
	"context"
	"crypto/tls"
	"errors"
	"math"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/http2"
)

const (
	pingSamples     = 3
	pingSamplesGame = 7
	pingGap         = 150 * time.Millisecond
	pingTimeout     = 6 * time.Second
)

// measurePing times round trips to the service itself. A tunnel accepts a connection before its exit has made
// it, so connecting proves nothing there: only an answer from the far server is timed.
func measurePing(ctx context.Context, dial DialFunc, site Site, r *SiteResult) {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	samples := pingSamples
	if site.Category == CategoryGames {
		samples = pingSamplesGame
	}
	for _, target := range site.targets {
		u, err := url.Parse(target)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		if trips := roundTrips(ctx, dial, u, samples); len(trips) > 0 {
			r.PingMs, r.JitterMs, r.PingHost = middle(trips), spread(trips), u.Hostname()
		}
		return
	}
}

func roundTrips(ctx context.Context, dial DialFunc, u *url.URL, samples int) []time.Duration {
	conn, h2, err := reach(ctx, dial, u)
	if err != nil {
		return nil
	}
	if h2 {
		trips := http2Pings(ctx, conn, samples)
		_ = conn.Close()
		if len(trips) > 0 {
			return trips
		}
		if conn, _, err = reach(ctx, dial, u); err != nil {
			return nil
		}
	}
	var trips []time.Duration
	for {
		trip, err := rejected(ctx, conn)
		_ = conn.Close()
		if err != nil {
			return trips
		}
		if trips = append(trips, trip); len(trips) == samples {
			return trips
		}
		if conn, _, err = reach(ctx, dial, u); err != nil {
			return trips
		}
	}
}

// reach opens a connection to the site and says whether it speaks HTTP/2.
func reach(ctx context.Context, dial DialFunc, u *url.URL) (net.Conn, bool, error) {
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[u.Scheme]
	}
	raw, err := dial(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return nil, false, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(deadline)
	}
	if u.Scheme == "http" {
		return raw, false, nil
	}
	conn := tls.Client(raw, &tls.Config{ServerName: u.Hostname(), NextProtos: []string{"h2", "http/1.1"}, MinVersion: tls.VersionTLS12})
	if err := conn.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, false, err
	}
	return conn, conn.ConnectionState().NegotiatedProtocol == "h2", nil
}

// http2Pings uses the protocol's own ping, which the server answers at once whatever its pages are doing.
func http2Pings(ctx context.Context, conn net.Conn, samples int) []time.Duration {
	// net/http's own ClientConn has no Ping.
	client, err := (&http2.Transport{}).NewClientConn(conn) //nolint:staticcheck
	if err != nil {
		return nil
	}
	defer client.Close()
	// The first one also waits for the settings the two sides exchange, so it is not counted.
	if client.Ping(ctx) != nil {
		return nil
	}
	var trips []time.Duration
	for len(trips) < samples {
		start := time.Now()
		if client.Ping(ctx) != nil {
			break
		}
		trips = append(trips, time.Since(start))
		select {
		case <-ctx.Done():
			return trips
		case <-time.After(pingGap):
		}
	}
	return trips
}

// rejected times the answer to a request without a host name, which a server must turn down (RFC 9112) and so
// answers without asking whatever stands behind it.
func rejected(ctx context.Context, conn net.Conn) (time.Duration, error) {
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	start := time.Now()
	if _, err := conn.Write([]byte("GET / HTTP/1.1\r\n\r\n")); err != nil {
		return 0, err
	}
	head := make([]byte, 5)
	if n, err := conn.Read(head); err != nil {
		return 0, err
	} else if !strings.HasPrefix("HTTP/", string(head[:n])) {
		return 0, errors.New("not an HTTP answer")
	}
	return time.Since(start), nil
}

func middle(trips []time.Duration) float64 {
	sorted := slices.Sorted(slices.Values(trips))
	return millis(sorted[len(sorted)/2])
}

// spread is the mean difference between one round trip and the next.
func spread(trips []time.Duration) float64 {
	if len(trips) < 2 {
		return 0
	}
	var total time.Duration
	for i := 1; i < len(trips); i++ {
		total += (trips[i] - trips[i-1]).Abs()
	}
	return millis(total / time.Duration(len(trips)-1))
}

func millis(d time.Duration) float64 {
	return max(math.Round(float64(d)/float64(time.Millisecond)*10)/10, 0.1)
}
