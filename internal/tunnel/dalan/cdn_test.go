package dalan

import (
	"bytes"
	"context"
	stdtls "crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// cdn is a site in the middle that opens the TLS of its visitors and passes their requests to one server.
type cdn struct {
	addr string
	mu   sync.Mutex
	seen bytes.Buffer
	last *http.Request
}

func (c *cdn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seen.Write(p)
}

// tapped notes what the CDN reads from the server behind it.
type tapped struct {
	net.Conn
	to io.Writer
}

func (c tapped) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	_, _ = c.to.Write(p[:n])
	return n, err
}

func (c tapped) Write(p []byte) (int, error) {
	_, _ = c.to.Write(p)
	return c.Conn.Write(p)
}

func newCDN(t *testing.T, origin string) *cdn {
	t.Helper()
	c := &cdn{}
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: origin})
	proxy.Transport = &http.Transport{Dial: func(network, addr string) (net.Conn, error) { //nolint:staticcheck // the shortest way in
		raw, err := stdtls.Dial(network, addr, &stdtls.Config{InsecureSkipVerify: true, ServerName: "cdn.example.com"}) //nolint:gosec // a test
		return tapped{raw, c}, err
	}}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.last = r.Clone(r.Context())
		c.mu.Unlock()
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.CloseClientConnections)
	c.addr = srv.Listener.Addr().String()
	return c
}

func TestUsersGoThroughTheCDNWhenNoDirectWayIsOpen(t *testing.T) {
	e := newEnds(t, 3)
	middle := newCDN(t, e.entry.Listen)
	e.entry.CDN, e.exit.CDN = middle.addr, middle.addr
	e.entry.Status = filepath.Join(t.TempDir(), "s")
	start(t, e.entry)
	start(t, e.exit)
	c := dialUser(t, e.user)
	echoes(t, c, noise(1<<20), nil)
	waitStatus(t, e.entry.Status, uses(pathHTTPS))
	e.gate.up.Store(true)
	e.gate.down.Store(true)
	secret := bytes.Repeat([]byte("nobody in the middle reads this "), 4096)
	echoes(t, c, secret, nil)
	echoes(t, c, noise(8<<20), nil)
	waitStatus(t, e.entry.Status, uses(pathCDN))
	middle.mu.Lock()
	defer middle.mu.Unlock()
	if n := middle.seen.Len(); n < 8<<20 {
		t.Fatalf("only %d bytes went through the CDN", n)
	}
	if bytes.Contains(middle.seen.Bytes(), secret[:32]) {
		t.Error("the CDN can read what users send")
	}
}

func TestTheCDNCannotUseARequestAgain(t *testing.T) {
	e := newEnds(t, 1)
	middle := newCDN(t, e.entry.Listen)
	e.entry.CDN, e.exit.CDN, e.exit.Dial = middle.addr, middle.addr, freePort(t, "tcp")
	start(t, e.entry)
	start(t, e.exit)
	echoes(t, dialUser(t, e.user), []byte("up"), nil)
	time.Sleep(100 * time.Millisecond)
	middle.mu.Lock()
	r := middle.last
	middle.mu.Unlock()
	req, err := http.NewRequest(http.MethodGet, "https://"+e.entry.Listen+r.URL.Path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = r.Header
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &stdtls.Config{InsecureSkipVerify: true}}} //nolint:gosec // a test
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("the same request again got %s, want what a stranger sees", res.Status)
	}
}

func TestAnotherServerOfTheCDNIsTriedWhenOneDoesNotReachTheTunnel(t *testing.T) {
	e := newEnds(t, 1)
	middle := newCDN(t, e.entry.Listen)
	_, port, _ := net.SplitHostPort(middle.addr)
	dead := newCDN(t, freePort(t, "tcp")) // it answers visitors, but nothing is behind it
	_, deadPort, _ := net.SplitHostPort(dead.addr)
	e.entry.CDN, e.exit.CDN, e.exit.Dial = middle.addr, "127.0.0.2:"+port, freePort(t, "tcp")
	e.exit.CDNAddresses = []string{"127.0.0.3", "127.0.0.1"}
	start(t, e.entry)
	start(t, e.exit)
	echoes(t, dialUser(t, e.user), noise(1<<20), nil)

	_, err := dialCDN(t.Context(), dead.addr, "127.0.0.1:"+deadPort, testSecret, hello{})
	if !errors.Is(err, errCDNCut) {
		t.Fatalf("a CDN that cannot reach the server behind it gave %v", err)
	}
}

func TestEveryServerOfTheCDNGetsItsTurnUntilOneWorks(t *testing.T) {
	old := lookupEdges
	defer func() { lookupEdges = old }()
	lookupEdges = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("192.0.2.2"), netip.MustParseAddr("192.0.2.1")}, nil
	}
	var e edges
	pick := func() string { return e.pick(t.Context(), "cdn.example.com:443", []string{"198.51.100.7"}) }
	for _, want := range []string{"198.51.100.7:443", "192.0.2.1:443", "192.0.2.2:443", "198.51.100.7:443"} {
		if got := pick(); got != want {
			t.Fatalf("tried %s, want %s", got, want)
		}
	}
	e.learn("192.0.2.2:443", nil)
	if a, b := pick(), pick(); a != "192.0.2.2:443" || b != a {
		t.Fatalf("after one worked, %s and %s were tried", a, b)
	}
	e.learn("192.0.2.2:443", errCDNCut)
	if got := pick(); got != "192.0.2.1:443" {
		t.Fatalf("after it stopped working, %s was tried", got)
	}
}
