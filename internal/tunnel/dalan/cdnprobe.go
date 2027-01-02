package dalan

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/netip"
	"time"
)

const (
	// edgeWait is how long a server of a CDN may take to pick up before a scan calls it silent.
	edgeWait = 3 * time.Second
	// loadSize goes each way in a test with data. Filters let the first one to ten KB of a connection pass.
	loadSize  = 64 << 10
	loadPiece = 8 << 10
	loadWait  = 10 * time.Second
)

var errCDNStops = errors.New("it connects, but stops carrying data after the first few KB, as behind a filter that freezes connections")

// CDNProbe is how one server of a CDN did on the way to the end of a tunnel that listens behind it.
type CDNProbe struct {
	Took time.Duration
	// Answers tells that the server spoke, whether or not it led to the tunnel.
	Answers bool
	// Loaded tells that data went there and back. An end before 0.8.4 refuses that, and then only Err counts.
	Loaded bool
	Err    error
}

// ProbeCDN asks whether the server of a CDN at address leads to the tunnel behind domain, and with load whether data
// gets through it. The tunnel takes no connection from it.
func ProbeCDN(ctx context.Context, address netip.Addr, domain, secret string, load bool) CDNProbe {
	addr, _ := cdnAddr(domain)
	_, port, _ := net.SplitHostPort(addr)
	edge := net.JoinHostPort(address.String(), port)
	c, err := (&net.Dialer{Timeout: edgeWait}).DialContext(ctx, "tcp", edge)
	if err != nil {
		return CDNProbe{Err: err}
	}
	_ = c.Close()
	h := hello{Path: 1, Probe: !load, Load: load}
	_, _ = rand.Read(h.Session[:])
	start := time.Now()
	way, err := dialCDN(ctx, edge, domain, secret, h)
	p := CDNProbe{Took: time.Since(start), Answers: true}
	switch {
	case errors.Is(err, errSessionGone): // only the other end of this tunnel can say so
	case err != nil:
		p.Answers = errors.Is(err, errCDNCut) || errors.Is(err, errCDNRefused) || errors.Is(err, errNotDalan)
		p.Err = err
	case load:
		if carryLoad(ctx, way, true) != nil {
			p.Err = errCDNStops
		}
		p.Loaded = p.Err == nil
	default:
		_ = way.Close()
	}
	return p
}

// carryLoad sends and takes loadSize bytes over c, in this order or the other, and closes it.
func carryLoad(ctx context.Context, c io.ReadWriteCloser, sendFirst bool) error {
	defer c.Close()
	ctx, cancel := context.WithTimeout(ctx, loadWait)
	defer cancel()
	defer context.AfterFunc(ctx, func() { _ = c.Close() })()
	send := func() error {
		piece := make([]byte, loadPiece)
		for range loadSize / loadPiece {
			if _, err := c.Write(piece); err != nil {
				return err
			}
		}
		return nil
	}
	take := func() error {
		_, err := io.CopyN(io.Discard, c, loadSize)
		return err
	}
	if sendFirst {
		return errors.Join(send(), take())
	}
	if err := take(); err != nil {
		return err
	}
	return send()
}

// answerLoad is the other side of a test with data.
func answerLoad(c io.ReadWriteCloser) { _ = carryLoad(context.Background(), c, false) }
