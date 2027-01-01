package dnstunnel

import (
	"context"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"masterdnsvpn-go/embed"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	vayclient "github.com/net2share/vaydns/client"
	"github.com/net2share/vaydns/noise"
)

const (
	handshakeTimeout = 20 * time.Second
	healthTimeout    = 12 * time.Second
	// measured is how much a stream has to bring before its speed says something about its engine.
	measured = 32 << 10
	// masterPatience is how long MasterDNS may be without an answer before it starts anew with other resolvers.
	masterPatience = 2 * time.Minute
)

var errNoResolver = errors.New("no resolver answers yet")

// carrier is one engine at the entry, with what the last streams showed about it.
type carrier struct {
	id   string
	dial func(ctx context.Context) (net.Conn, error)

	mu       sync.Mutex
	up       bool
	fails    int
	delay    time.Duration
	rate     float64 // smoothed bytes a second of the streams that brought enough
	rateAt   time.Time
	lastByte atomic.Int64 // unix milliseconds
	streams  atomic.Int64
	upBytes  atomic.Int64
	down     atomic.Int64
}

func (c *carrier) isUp() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.up
}

func (c *carrier) setHealth(ok bool, delay time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ok {
		c.up, c.fails, c.delay = true, 0, delay
		return
	}
	if c.fails++; c.fails >= 2 {
		c.up = false
	}
}

// learnRate remembers how fast a stream was. One that waited for its user more than for the tunnel says little.
func (c *carrier) learnRate(bytes int64, active time.Duration) {
	if bytes < measured || active <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	rate := float64(bytes) / active.Seconds()
	if c.rate == 0 || time.Since(c.rateAt) > 10*time.Minute {
		c.rate = rate
	}
	c.rate, c.rateAt = (3*c.rate+rate)/4, time.Now()
}

func (c *carrier) weight() float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Since(c.rateAt) > 10*time.Minute {
		return 0
	}
	return c.rate
}

// check proves the whole way: the relay of the exit answers a SOCKS greeting. Traffic of users is proof as well.
func (c *carrier) check(ctx context.Context, every time.Duration) {
	if c.isUp() && time.Since(time.UnixMilli(c.lastByte.Load())) < every {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	conn, err := c.dial(ctx)
	if err != nil {
		c.setHealth(false, 0)
		return
	}
	defer conn.Close()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	start := time.Now()
	if _, err := conn.Write([]byte{5, 1, 2}); err != nil {
		c.setHealth(false, 0)
		return
	}
	_, err = io.ReadFull(conn, make([]byte, 2))
	c.setHealth(err == nil, time.Since(start))
}

// vayEngine is the client of VayDNS, which takes new resolvers while its streams stay open.
type vayEngine struct {
	cfg Config
	log *slog.Logger

	mu     sync.Mutex
	tunnel *vayclient.Tunnel
	record string
}

func (v *vayEngine) use(set Set) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(set.Vay) == 0 {
		return
	}
	var list []vayclient.Resolver
	for _, addr := range set.Vay {
		list = append(list, vayclient.Resolver{ResolverType: vayclient.ResolverTypeUDP, ResolverAddr: addr})
	}
	if v.tunnel != nil && v.record == set.Record {
		if err := v.tunnel.SetResolvers(list); err != nil {
			v.log.Warn("VayDNS did not take the resolvers", "error", err)
		}
		return
	}
	server, err := vayclient.NewTunnelServer(v.cfg.VayDomain, hex.EncodeToString(noise.PubkeyFromPrivkey(derive(v.cfg.Secret, "noise"))))
	if err != nil {
		v.log.Warn("VayDNS cannot start", "error", err)
		return
	}
	server.RecordType = set.Record
	old := v.tunnel
	v.tunnel = &vayclient.Tunnel{Resolvers: list, TunnelServer: server, Logger: v.log, ReconnectMaxDelay: 10 * time.Second}
	v.record = set.Record
	if old != nil {
		go old.Close()
	}
}

func (v *vayEngine) dial(ctx context.Context) (net.Conn, error) {
	v.mu.Lock()
	t := v.tunnel
	v.mu.Unlock()
	if t == nil {
		return nil, errNoResolver
	}
	return t.Dial(ctx)
}

func (v *vayEngine) close() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.tunnel != nil {
		v.tunnel.Close()
		v.tunnel = nil
	}
}

// masterEngine is the client of MasterDNS. It reads its resolvers once, so new ones mean a new start.
type masterEngine struct {
	cfg  Config
	log  *slog.Logger
	addr string

	mu      sync.Mutex
	first   time.Time // when there was something to start with
	list    []string
	stop    context.CancelFunc
	done    chan struct{}
	started time.Time
}

// use starts the engine once there are enough resolvers or none came for a while. A new start cuts its streams, so
// it waits until most resolvers are gone, or many came and nobody uses it, or it has not worked for long.
func (m *masterEngine) use(ctx context.Context, set Set, works, idle bool, patience time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(set.Master) == 0 {
		return
	}
	kept := 0
	for _, r := range m.list {
		for _, n := range set.Master {
			if n == r {
				kept++
			}
		}
	}
	if m.first.IsZero() {
		m.first = time.Now()
	}
	grew := len(set.Master) >= 4*len(m.list) || idle && len(set.Master) >= 2*len(m.list)
	switch {
	case m.stop == nil && len(set.Master) < enough && time.Since(m.first) < patience:
		return
	case m.stop == nil:
	case works && 2*kept >= len(m.list) && !grew:
		return
	case !works && time.Since(m.started) < masterPatience:
		return
	case !works && sameMembers(m.list, set.Master) && time.Since(m.started) < 5*masterPatience:
		return
	}
	m.halt()
	port, err := freePort()
	if err != nil {
		m.log.Warn("MasterDNS has no local port", "error", err)
		return
	}
	file, err := os.CreateTemp("", "dalan-resolvers-*")
	if err != nil {
		m.log.Warn("MasterDNS cannot write its resolvers", "error", err)
		return
	}
	var lines strings.Builder
	for _, r := range set.Master {
		lines.WriteString(r + "\n")
	}
	_, err = file.WriteString(lines.String())
	if err = errors.Join(err, file.Close()); err != nil {
		m.log.Warn("MasterDNS cannot write its resolvers", "error", err)
		return
	}
	ctx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	m.list, m.stop, m.done, m.started, m.addr = set.Master, stop, done, time.Now(), net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	go func() {
		defer close(done)
		defer os.Remove(file.Name())
		for ctx.Err() == nil {
			if err := embed.RunClient(ctx, filepath.Clean(file.Name()), m.settings(port)); err != nil && ctx.Err() == nil {
				m.log.Warn("MasterDNS stopped", "error", err)
			}
			wait(ctx, 2*time.Second)
		}
	}()
}

// settings differ from the defaults where those did not connect over the slow resolvers of a blackout.
func (m *masterEngine) settings(port int) embed.Settings {
	return embed.Settings{
		"DOMAINS": []string{m.cfg.MasterDomain}, "LISTEN_IP": "127.0.0.1", "LISTEN_PORT": port,
		"DATA_ENCRYPTION_METHOD": 1, "ENCRYPTION_KEY": masterKey(m.cfg.Secret), "LOG_LEVEL": "ERROR",
		"LOCAL_DNS_ENABLED": false, "LOCAL_DNS_CACHE_PERSIST_TO_FILE": false,
		"MICRO_BURST_TEST_ENABLED": false, "RECHECK_BURST_TEST_ENABLED": false,
		"MIN_DOWNLOAD_MTU": 100, "MAX_DOWNLOAD_MTU": 800, "MAX_ACTIVE_RESOLVERS": 0,
		"INTERACTIVE_STATS_ENABLED": false, "AUTO_SAVE_RANKED_RESOLVERS": false, "SAVE_MTU_SERVERS_TO_FILE": false,
	}
}

func (m *masterEngine) halt() {
	if m.stop != nil {
		m.stop()
		<-m.done
		m.stop = nil
	}
}

func (m *masterEngine) close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.halt()
}

// dial opens a stream and hides it with the same Noise handshake that VayDNS uses.
func (m *masterEngine) dial(ctx context.Context) (net.Conn, error) {
	m.mu.Lock()
	addr := m.addr
	m.mu.Unlock()
	if addr == "" {
		return nil, errNoResolver
	}
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	inner, err := noise.NewClient(c, noise.PubkeyFromPrivkey(derive(m.cfg.Secret, "noise")))
	if !stop() || err != nil {
		c.Close()
		return nil, errors.Join(err, ctx.Err())
	}
	return hiddenConn{c, inner}, nil
}

type hiddenConn struct {
	net.Conn
	inner io.ReadWriteCloser
}

func (c hiddenConn) Read(p []byte) (int, error)  { return c.inner.Read(p) }
func (c hiddenConn) Write(p []byte) (int, error) { return c.inner.Write(p) }
func (c hiddenConn) Close() error                { return c.inner.Close() }

// CloseWrite does nothing, since a stream of MasterDNS has no half close: the other direction goes on.
func (c hiddenConn) CloseWrite() error { return nil }

func freePort() (int, error) {
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}
