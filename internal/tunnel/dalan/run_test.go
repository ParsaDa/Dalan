package dalan

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/certstore/certtest"
)

const (
	testSecret = "a-secret-long-enough-for-tests"
	testDomain = "tunnel.example.com"
	slowRate   = 200 << 10
	crawlRate  = 60 << 10
)

// freePort stays below the range that outgoing connections take their ports from.
func freePort(t *testing.T, network string) string {
	t.Helper()
	for range 100 {
		addr := fmt.Sprintf("127.0.0.1:%d", 10000+rand.IntN(9000))
		var c io.Closer
		var err error
		if network == "udp" {
			c, err = net.ListenPacket("udp", addr)
		} else {
			c, err = net.Listen("tcp", addr)
		}
		if err == nil {
			_ = c.Close()
			return addr
		}
	}
	t.Fatal("no free port")
	return ""
}

// gate stands between the two ends and can reset every connection at once.
type gate struct {
	addr string
	// deaf drops what comes from the dialler (up) or the listener (down) while the connections stay open;
	// after counts bytes a new connection may pass before that.
	up, down atomic.Bool
	after    atomic.Int64
	// narrow lets each connection pass only slowRate bytes a second after so many bytes.
	narrow atomic.Int64
	// crawler is the one connection, counted from 1, that passes only crawlRate from now on.
	crawler atomic.Int64
	mu      sync.Mutex
	conns   []*net.TCPConn
	total   int
}

func newGate(t *testing.T, to string) *gate {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	g := &gate{addr: l.Addr().String()}
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", to)
			if err != nil {
				_ = in.Close()
				continue
			}
			g.mu.Lock()
			g.conns = append(g.conns, in.(*net.TCPConn), out.(*net.TCPConn))
			g.total++
			number := int64(g.total)
			g.mu.Unlock()
			var passed atomic.Int64
			go g.pass(in, out, &g.down, &passed, number)
			go g.pass(out, in, &g.up, &passed, number)
		}
	}()
	return g
}

func (g *gate) pass(dst, src net.Conn, deaf *atomic.Bool, passed *atomic.Int64, number int64) {
	defer dst.Close()
	b := make([]byte, 32<<10)
	for {
		n, err := src.Read(b)
		if err != nil {
			return
		}
		if deaf.Load() && passed.Load() >= g.after.Load() {
			continue
		}
		if most := g.narrow.Load(); passed.Add(int64(n)) > most && most > 0 {
			time.Sleep(time.Duration(n) * time.Second / slowRate)
		}
		if g.crawler.Load() == number {
			time.Sleep(time.Duration(n) * time.Second / crawlRate)
		}
		if _, err := dst.Write(b[:n]); err != nil {
			return
		}
	}
}

func (g *gate) cut() {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, c := range g.conns {
		_ = c.SetLinger(0)
		_ = c.Close()
	}
	g.conns = nil
}

func (g *gate) opened() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.total
}

type ends struct {
	entry, exit Config
	gate        *gate
	user, udp   string
	refused     string
}

func start(t *testing.T, c Config) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, c) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			if err := <-done; err != nil {
				t.Errorf("the tunnel ended with %v", err)
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

// newEnds describes a reverse tunnel: the entry listens and the exit dials it through a gate.
func newEnds(t *testing.T, connections int) *ends {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); _ = c.Close() }()
		}
	}()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	go func() {
		b := make([]byte, 2048)
		for {
			n, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(b[:n], from)
		}
	}()
	dir := t.TempDir()
	cert, key := certtest.NewCA(t).Pair(t, time.Now().Add(-time.Hour), time.Now().Add(time.Hour), testDomain)
	files := map[string]string{"c.pem": cert, "k.pem": key}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	e := &ends{user: freePort(t, "tcp"), udp: freePort(t, "udp"), refused: freePort(t, "tcp")}
	listen := freePort(t, "tcp")
	e.gate = newGate(t, listen)
	e.entry = Config{
		Entry: true, Secret: testSecret, Listen: listen, Cert: filepath.Join(dir, "c.pem"), Key: filepath.Join(dir, "k.pem"),
		Forwards: []Forward{{Listen: e.user}, {Listen: e.udp, UDP: true}, {Listen: e.refused}},
	}
	e.exit = Config{
		Secret: testSecret, Dial: e.gate.addr, Domain: testDomain, Connections: connections,
		Forwards: []Forward{{Target: l.Addr().String()}, {Target: pc.LocalAddr().String(), UDP: true}, {Target: freePort(t, "tcp")}},
	}
	return e
}

func dialUser(t *testing.T, addr string) net.Conn {
	t.Helper()
	var err error
	for range 200 {
		var c net.Conn
		if c, err = net.Dial("tcp", addr); err == nil {
			t.Cleanup(func() { _ = c.Close() })
			_ = c.SetDeadline(time.Now().Add(40 * time.Second))
			return c
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(err)
	return nil
}

func echoes(t *testing.T, c net.Conn, data []byte, during func()) {
	t.Helper()
	go func() { _, _ = c.Write(data) }()
	if during != nil {
		go during()
	}
	h := sha256.New()
	n, err := io.CopyN(h, c, int64(len(data)))
	if err != nil || [32]byte(h.Sum(nil)) != sha256.Sum256(data) {
		t.Fatalf("got %d of %d bytes back, err=%v", n, len(data), err)
	}
}

func TestTunnelCarriesTCPAndUDP(t *testing.T) {
	for _, direct := range []bool{false, true} {
		name := map[bool]string{false: "reverse", true: "direct"}[direct]
		t.Run(name, func(t *testing.T) {
			e := newEnds(t, 3)
			if direct { // the entry dials and the exit listens
				a, b := &e.entry, &e.exit
				b.Listen, b.Cert, b.Key, a.Listen, a.Cert, a.Key = a.Listen, a.Cert, a.Key, "", "", ""
				a.Dial, a.Domain, a.Connections, b.Dial = b.Dial, b.Domain, b.Connections, ""
			}
			start(t, e.entry)
			start(t, e.exit)
			echoes(t, dialUser(t, e.user), noise(3<<20), nil)
			u, err := net.Dial("udp", e.udp)
			if err != nil {
				t.Fatal(err)
			}
			defer u.Close()
			for _, size := range []int{20, 1200} {
				want := noise(size)
				_, _ = u.Write(want)
				_ = u.SetReadDeadline(time.Now().Add(3 * time.Second))
				got := make([]byte, 2048)
				if n, err := u.Read(got); err != nil || !bytes.Equal(got[:n], want) {
					t.Fatalf("a UDP packet of %d bytes came back as %d bytes, %v", size, n, err)
				}
			}
		})
	}
}

func TestUserConnectionSurvivesCutConnections(t *testing.T) {
	e := newEnds(t, 4)
	start(t, e.entry)
	start(t, e.exit)
	c := dialUser(t, e.user)
	echoes(t, c, []byte("up"), nil)
	echoes(t, c, noise(64<<20), func() {
		for range 3 {
			time.Sleep(60 * time.Millisecond)
			e.gate.cut()
		}
	})
	if n := e.gate.opened(); n < 8 {
		t.Fatalf("only %d connections were made, so none was cut while in use", n)
	}
}

func TestFarEndRestart(t *testing.T) {
	for _, who := range []string{"dialler", "listener"} {
		t.Run(who, func(t *testing.T) {
			e := newEnds(t, 2)
			again := e.exit
			stops := map[string]func(){"listener": start(t, e.entry), "dialler": start(t, e.exit)}
			old := dialUser(t, e.user)
			echoes(t, old, []byte("before"), nil)
			stops[who]()
			if who == "listener" {
				again = e.entry
			}
			start(t, again)
			if _, err := io.ReadAll(old); err != nil && errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatal("a connection of the ended session hangs")
			}
			deadline := time.Now().Add(15 * time.Second)
			for {
				c := dialUser(t, e.user)
				_, _ = c.Write([]byte("after"))
				b := make([]byte, 5)
				if _, err := io.ReadFull(c, b); err == nil && string(b) == "after" {
					return
				}
				if time.Now().After(deadline) {
					t.Fatal("new connections do not work after the restart")
				}
			}
		})
	}
}

func TestRefusedTargetClosesTheUser(t *testing.T) {
	e := newEnds(t, 1)
	start(t, e.entry)
	start(t, e.exit)
	c := dialUser(t, e.refused)
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("the user of a closed target got %v", err)
	}
}

func TestRotation(t *testing.T) {
	e := newEnds(t, 2)
	e.exit.RotateMB = 4
	start(t, e.entry)
	start(t, e.exit)
	c := dialUser(t, e.user)
	for range 8 {
		echoes(t, c, noise(4<<20), nil)
		time.Sleep(slotCheck)
	}
	if n := e.gate.opened(); n < 6 {
		t.Fatalf("64 MB passed with 4 MB per connection, but only %d connections were made", n)
	}
}

func visit(t *testing.T, addr, path string, cookie string) *http.Response {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // a throwaway authority
	}}
	req, _ := http.NewRequest(http.MethodGet, "https://"+testDomain+path, nil)
	if cookie != "" {
		req.Header.Set("Cookie", cookieName+"="+cookie)
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func TestStrangersSeeTheSite(t *testing.T) {
	e := newEnds(t, 1)
	start(t, e.entry)
	dialUser(t, e.entry.Listen)
	res := visit(t, e.entry.Listen, "/", "")
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "<h1>Welcome</h1>") {
		t.Fatalf("a visitor got %d %q", res.StatusCode, body)
	}
	h := hello{Session: [16]byte{5}, Path: 1, First: true}
	if _, err := dialHTTPS(context.Background(), e.entry.Listen, testDomain, "another secret, just as long", h); !errors.Is(err, errNotDalan) {
		t.Fatalf("a wrong secret gave %v", err)
	}
	// A token that was right on some other connection proves nothing on this one.
	stale := append(h.bytes(), proof(testSecret, bytes.Repeat([]byte{1}, 32), "dialer", h.bytes())...)
	res = visit(t, e.entry.Listen, "/ws", base64.RawURLEncoding.EncodeToString(stale))
	if res.StatusCode != http.StatusNotFound || res.Header.Get(proofHeader) != "" {
		t.Fatalf("a token of another connection got %d", res.StatusCode)
	}
	h.First = false
	if _, err := dialHTTPS(context.Background(), e.entry.Listen, testDomain, testSecret, h); !errors.Is(err, errSessionGone) {
		t.Fatalf("a session nobody knows gave %v", err)
	}
}

func TestConfigRejects(t *testing.T) {
	good := Config{Secret: testSecret, Dial: "192.0.2.1:443", Domain: testDomain, Connections: 8, Forwards: []Forward{{Target: "127.0.0.1:80"}}}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	for want, change := range map[string]func(*Config){
		"secret":       func(c *Config) { c.Secret = "short" },
		"listen or":    func(c *Config) { c.Listen = ":443" },
		"certificate":  func(c *Config) { c.Dial, c.Listen = "", ":443" },
		"domain":       func(c *Config) { c.Domain = "" },
		"connections":  func(c *Config) { c.Connections = 65 },
		"rotateMB":     func(c *Config) { c.RotateMB = -1 },
		"unknown path": func(c *Config) { c.Paths = []string{"quic"} },
		"no path":      func(c *Config) { c.Paths = []string{pathUDP} },
		"not a range":  func(c *Config) { c.UDPPorts = "20000" },
		"1 to 1024":    func(c *Config) { c.UDPPorts = "20000-21024" },
		"udpHop":       func(c *Config) { c.UDPHop = -1 },
		"pingMbit":     func(c *Config) { c.PingMbit = 1001 },
		"no port":      func(c *Config) { c.Forwards = nil },
		"forward 1":    func(c *Config) { c.Entry = true },
	} {
		c := good
		change(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error about %q, got %v", want, err)
		}
	}
}

// withUDP opens the second way through, past the gate.
// After a choke one connection may stay slow while the others are back, and what it holds must not hold up the users.
func TestConnectionLeftCrawlingIsReplacedWithoutSmart(t *testing.T) {
	e := newEnds(t, 4)
	start(t, e.entry)
	start(t, e.exit)
	c := dialUser(t, e.user)
	echoes(t, c, noise(8<<20), nil)
	e.gate.crawler.Store(2)
	begin := time.Now()
	echoes(t, c, noise(24<<20), nil)
	if d := time.Since(begin); d > 8*time.Second {
		t.Fatalf("one crawling connection of 4 held the users up for %v", d)
	}
}

func (e *ends) withUDP(t *testing.T) {
	t.Helper()
	first := freeRange(t, 64)
	e.entry.UDPPorts = fmt.Sprintf("%d-%d", first, first+63)
	e.exit.UDPPorts = e.entry.UDPPorts
}

// steady sends one byte at a time through c and returns the longest wait for an echo until stop.
func steady(c net.Conn, stop <-chan struct{}) (longest time.Duration, err error) {
	b := make([]byte, 1)
	for {
		select {
		case <-stop:
			return longest, nil
		case <-time.After(5 * time.Millisecond):
		}
		start := time.Now()
		if _, err := c.Write(b); err != nil {
			return longest, err
		}
		if _, err := io.ReadFull(c, b); err != nil {
			return longest, err
		}
		longest = max(longest, time.Since(start))
	}
}

func TestDownloadContinues(t *testing.T) {
	for _, way := range []string{"both", "up", "down", "ping"} {
		t.Run(way, func(t *testing.T) {
			e := newEnds(t, 4)
			if way == "ping" {
				needPing(t)
				e.withPing()
			} else {
				e.withUDP(t)
			}
			start(t, e.entry)
			start(t, e.exit)
			c, small := dialUser(t, e.user), dialUser(t, e.user)
			echoes(t, c, noise(1<<20), nil)
			stop := make(chan struct{})
			type result struct {
				longest time.Duration
				err     error
			}
			got := make(chan result, 1)
			go func() { l, err := steady(small, stop); got <- result{l, err} }()
			echoes(t, c, noise(96<<20), func() {
				time.Sleep(50 * time.Millisecond)
				e.gate.up.Store(way != "down")
				e.gate.down.Store(way != "up")
			})
			time.Sleep(time.Second)
			close(stop)
			// About 1.5 s on an idle machine; the rest is room for a busy one under the race detector.
			if r := <-got; r.err != nil || r.longest > 5*time.Second {
				t.Fatalf("a user waited %v, err=%v", r.longest, r.err)
			}
		})
	}
}

func TestUDPAlone(t *testing.T) {
	e := newEnds(t, 1)
	e.withUDP(t)
	e.entry.Paths, e.exit.Paths = []string{"udp"}, []string{"udp"}
	e.entry.Cert, e.entry.Key = "", ""
	start(t, e.entry)
	start(t, e.exit)
	echoes(t, dialUser(t, e.user), noise(16<<20), nil)
	if n := e.gate.opened(); n != 0 {
		t.Fatalf("%d HTTPS connections were made", n)
	}
}
