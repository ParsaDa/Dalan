package dalan

import (
	"bytes"
	stdtls "crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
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
