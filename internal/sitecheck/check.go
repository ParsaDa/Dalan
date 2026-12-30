package sitecheck

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	StatusOpen    = "open"
	StatusPartial = "partial"
	StatusRefused = "refused"
	StatusClosed  = "closed"
	// StatusUnknown is a ping that got no answer, which happens to servers that work.
	StatusUnknown = "unknown"

	ReasonCountry   = "country"
	ReasonForbidden = "forbidden"
	ReasonFiltered  = "filtered"
	ReasonDNS       = "dns"
	ReasonTimeout   = "timeout"
	ReasonReset     = "reset"
	ReasonRefused   = "connRefused"
	ReasonCert      = "cert"
	ReasonSiteError = "siteError"
	ReasonNoPing    = "noPing"
	ReasonExitOld   = "exitOld"
	ReasonOther     = "other"

	targetTimeout = 8 * time.Second
	parallel      = 12
	maxBody       = 64 << 10

	// MaxCustom bounds the addresses an admin may add to the list.
	MaxCustom = 30
)

// userAgent is a browser's, because many sites answer a program with 403.
const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

// censorNet holds the addresses Iran's resolvers answer for a filtered name.
var censorNet = netip.MustParsePrefix("10.10.34.0/24")

// SiteResult is what one service answered over one path.
type SiteResult struct {
	Id     string `json:"id" example:"chatgpt"`
	Status string `json:"status" example:"refused"`
	Reason string `json:"reason" example:"country"`
	Host   string `json:"host" example:"api.openai.com"`
	Detail string `json:"detail" example:"HTTP 403"`
	// PingMs is the round trip to PingHost over this path and JitterMs how much it varied; 0 is not measured.
	PingMs   float64 `json:"pingMs" example:"96.4"`
	JitterMs float64 `json:"jitterMs" example:"2.1"`
	PingHost string  `json:"pingHost" example:"api.openai.com"`
}

// DialFunc opens a connection over the path under test.
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// Custom turns an address the admin typed into a site of the list.
func Custom(address string) (Site, error) {
	address = strings.ToLower(strings.TrimSpace(address))
	if ip, err := netip.ParseAddr(address); err == nil && ip.Is4() {
		return Site{Id: "custom:" + address, Name: address, Category: CategoryCustom, PingOnly: true, pings: []netip.Addr{ip}}, nil
	}
	raw := address
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		!strings.Contains(u.Hostname(), ".") || strings.ContainsAny(u.Host, " ,") || u.User != nil {
		return Site{}, fmt.Errorf("%q is not a site address", address)
	}
	if u.Path == "" {
		u.Path = "/"
	}
	name := strings.TrimSuffix(strings.TrimPrefix(address, "https://"), "/")
	return Site{Id: "custom:" + name, Name: name, Category: CategoryCustom, targets: []string{u.String()}, anyProtocol: u.Port() != ""}, nil
}

// Run checks every site over the path, a few at a time, and hands each result over as it arrives.
func Run(ctx context.Context, path Path, sites []Site, done func(SiteResult)) {
	slots := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for _, site := range sites {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return
		}
		wg.Go(func() {
			defer func() { <-slots }()
			result := check(ctx, path, site)
			if ctx.Err() == nil {
				done(result)
			}
		})
	}
	wg.Wait()
}

type answer struct {
	status, reason, host, detail string
}

// check asks every target at once. The service counts by its first target; an app host that fails makes it partial.
func check(ctx context.Context, path Path, site Site) SiteResult {
	if site.PingOnly {
		return pingOnly(ctx, path, site)
	}
	answers := make([]answer, len(site.targets))
	var wg sync.WaitGroup
	for i, target := range site.targets {
		wg.Go(func() { answers[i] = ask(ctx, path.Dial, site, target) })
	}
	wg.Wait()
	pick := answers[0]
	for _, a := range answers[1:] {
		if pick.status == StatusOpen && a.status != StatusOpen {
			pick = a
			if a.status == StatusClosed {
				pick.status = StatusPartial
			}
		}
	}
	r := SiteResult{Id: site.Id, Status: pick.status, Reason: pick.reason, Host: pick.host, Detail: pick.detail}
	if answers[0].status != StatusClosed {
		measurePing(ctx, path.Dial, site, &r)
	}
	return r
}

func ask(ctx context.Context, dial DialFunc, site Site, target string) answer {
	ctx, cancel := context.WithTimeout(ctx, targetTimeout)
	defer cancel()
	var (
		mu       sync.Mutex
		filtered bool
	)
	watched := func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := dial(ctx, network, addr)
		var peer string
		if err == nil {
			peer = conn.RemoteAddr().String()
		} else {
			var op *net.OpError
			if errors.As(err, &op) && op.Addr != nil {
				peer = op.Addr.String()
			}
		}
		if ap, perr := netip.ParseAddrPort(peer); perr == nil && censorNet.Contains(ap.Addr().Unmap()) {
			mu.Lock()
			filtered = true
			mu.Unlock()
		}
		return conn, err
	}
	var a answer
	if strings.Contains(target, "://") {
		a = askHTTP(ctx, watched, site, target)
		if a.status == StatusClosed && site.anyProtocol {
			_, address, _ := strings.Cut(strings.TrimSuffix(target, "/"), "://")
			a = askTCP(ctx, watched, address)
		}
	} else {
		a = askTCP(ctx, watched, target)
	}
	mu.Lock()
	defer mu.Unlock()
	if filtered {
		return answer{status: StatusClosed, reason: ReasonFiltered, host: a.host}
	}
	return a
}

// askTCP waits a moment after connecting, since a path that drops the connection accepts it first.
func askTCP(ctx context.Context, dial DialFunc, target string) answer {
	host, _, _ := net.SplitHostPort(target)
	conn, err := dial(ctx, "tcp", target)
	if err != nil {
		return failed(host, err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := conn.Read(make([]byte, 1)); err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
		return failed(host, err)
	}
	return answer{status: StatusOpen, host: host}
}

func askHTTP(ctx context.Context, dial DialFunc, site Site, target string) answer {
	client := &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true, DialContext: dial, ForceAttemptHTTP2: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return answer{status: StatusClosed, reason: ReasonOther, detail: err.Error()}
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	host := req.URL.Hostname()
	resp, err := client.Do(req)
	if err != nil {
		return failed(host, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	seen := answer{status: StatusOpen, host: host, detail: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	refuse := func(reason string) answer {
		seen.status, seen.reason = StatusRefused, reason
		return seen
	}
	if resp.StatusCode == http.StatusUnavailableForLegalReasons {
		return refuse(ReasonCountry)
	}
	for _, text := range site.refusals {
		if strings.Contains(resp.Header.Get("Location"), text) || strings.Contains(string(body), text) {
			return refuse(ReasonCountry)
		}
	}
	// Cloudflare's "are you human" page is a 403 a browser gets past, so the site is reachable.
	challenge := resp.Header.Get("Cf-Mitigated") == "challenge"
	if resp.StatusCode == http.StatusForbidden && !site.anyAnswer && !challenge {
		return refuse(ReasonForbidden)
	}
	if resp.StatusCode >= http.StatusInternalServerError && !site.anyAnswer {
		seen.status, seen.reason = StatusClosed, ReasonSiteError
	}
	return seen
}

func failed(host string, err error) answer {
	return answer{status: StatusClosed, reason: reasonOf(err), host: host, detail: err.Error()}
}

func reasonOf(err error) string {
	var (
		dns       *net.DNSError
		hostname  x509.HostnameError
		authority x509.UnknownAuthorityError
		verify    *tls.CertificateVerificationError
		timeout   net.Error
	)
	switch {
	case errors.As(err, &dns):
		return ReasonDNS
	case errors.As(err, &hostname), errors.As(err, &authority), errors.As(err, &verify):
		return ReasonCert
	case errors.Is(err, syscall.ECONNREFUSED):
		return ReasonRefused
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return ReasonTimeout
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.EPIPE):
		return ReasonReset
	}
	return ReasonOther
}
