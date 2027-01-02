package cdnscan

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"strings"
	"time"
)

const (
	pickUpWait = 3 * time.Second
	httpsPort  = "443"
)

// SitePort, siteRoots and siteWait are replaced by tests.
var (
	SitePort  = httpsPort
	siteRoots *x509.CertPool
	siteWait  = 10 * time.Second
)

var domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]{2,63}$`)

// Domain reads the domain somebody typed, "" when there is none.
func Domain(typed string) (string, error) {
	d := strings.ToLower(strings.TrimSpace(typed))
	d, _, _ = strings.Cut(strings.TrimPrefix(strings.TrimPrefix(d, "https://"), "http://"), "/")
	if _, err := netip.ParseAddr(d); d != "" && (err == nil || len(d) > 253 || !domainRe.MatchString(d)) {
		return "", fmt.Errorf("%q is not a domain such as cdn.example.com", typed)
	}
	return d, nil
}

// loadSize is sent to the site in a test with data. Filters let the first one to ten KB of a connection pass.
const loadSize = 64 << 10

// CheckSite asks the server of a CDN at address for the site of domain, with load by sending it data, or without a
// domain only whether it answers.
func CheckSite(ctx context.Context, address netip.Addr, domain string, load bool) CDNCheck {
	out := CDNCheck{Address: address.String(), State: Silent}
	ctx, cancel := context.WithTimeout(ctx, siteWait)
	defer cancel()
	raw, err := (&net.Dialer{Timeout: pickUpWait}).DialContext(ctx, "tcp", net.JoinHostPort(out.Address, SitePort))
	if err != nil {
		out.Error = err.Error()
		return out
	}
	defer raw.Close()
	start := time.Now()
	conn := tls.Client(raw, &tls.Config{ServerName: domain, RootCAs: siteRoots, InsecureSkipVerify: domain == ""}) //nolint:gosec // without a name there is nothing to verify
	err = conn.HandshakeContext(ctx)
	var said tls.AlertError
	var wrong *tls.CertificateVerificationError
	switch {
	case domain == "" && (err == nil || errors.As(err, &said)): // many refuse a visitor that names no site, which is an answer
		out.State, out.LatencyMs = Works, sinceMs(start)
		return out
	case errors.As(err, &wrong):
		out.State, out.Error = Answers, fmt.Sprintf("it does not know %s: %v", domain, err)
		return out
	case errors.As(err, &said):
		out.State, out.Error = Answers, err.Error()
		return out
	case err != nil:
		out.Error = err.Error()
		return out
	}
	out.State = Answers
	size := 0
	if load {
		size = loadSize
	}
	status, sent, err := siteStatus(ctx, conn, domain, size)
	if errors.Is(err, context.DeadlineExceeded) && load {
		err = errStops
	}
	if err != nil {
		out.Error = err.Error()
		return out
	}
	if status >= http.StatusInternalServerError {
		out.Error = fmt.Sprintf("it answers %d, so it does not reach the server behind it", status)
		return out
	}
	out.State, out.LatencyMs, out.Loaded = Works, sinceMs(start), load && sent
	return out
}

var errStops = errors.New("it connects, but data does not get through, as behind a filter that freezes connections")

// siteStatus tells what the site answers and whether it took all size bytes before it did.
func siteStatus(ctx context.Context, conn net.Conn, domain string, size int) (status int, sent bool, err error) {
	t := &http.Transport{
		DisableKeepAlives: true,
		DialTLSContext:    func(context.Context, string, string) (net.Conn, error) { return conn, nil },
	}
	method, data := http.MethodGet, bytes.NewReader(make([]byte, size))
	if size > 0 {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://"+domain+"/", data)
	if err != nil {
		return 0, false, err
	}
	res, err := t.RoundTrip(req) // no redirect is followed: it is an answer of the server behind the CDN too
	if err != nil {
		return 0, false, err
	}
	_ = res.Body.Close()
	return res.StatusCode, data.Len() == 0, nil
}

func sinceMs(start time.Time) int64 { return max(1, time.Since(start).Milliseconds()) }
