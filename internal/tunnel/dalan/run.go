package dalan

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	mrand "math/rand/v2"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/certstore"
)

const (
	firstRetry = 200 * time.Millisecond
	lastRetry  = 5 * time.Second
	slotCheck  = 200 * time.Millisecond
	// backupReady is how many connections to the backup port stay open while the first port works.
	backupReady = 2
	// settleFor is how long after it started a session can still be the loser of two that crossed.
	settleFor = 10 * time.Second
	// blockedPause is the time between two connections to a port that lets none carry data.
	blockedPause = 8 * time.Second
	backWait     = 2 * time.Second
	// backPaths is where the end that otherwise listens starts to number its connections.
	backPaths = 1 << 31
)

var errNoAddress = errors.New("the address of the other server is not known until it connects once")

type tunnel struct {
	name  string
	cfg   Config
	ctx   context.Context
	doors *doors
	// peer finds another tunnel of this process by its name, for the users of this one while it is down.
	peer  func(name string) *tunnel
	flows *flows
	udp   *dialler
	ping  *dialler
	raw   *dialler

	mu      sync.Mutex
	current *Session
	// came is the address the other end dialled from.
	came    string
	joining sync.Mutex
	// proposed is the session this end offers while it dials; the other end may offer its own at the same time.
	proposed *Session
	changed  chan struct{}
	// upAt is when the tunnel last carried data, in Unix nanoseconds.
	upAt atomic.Int64
	// backups can change while the tunnel runs.
	backups  atomic.Pointer[[]string]
	tests    tests
	failures failures
	edges    edges
	// looked and halfOpen belong to the reporter.
	looked   time.Time
	halfOpen string
}

func newTunnel(name string, c Config, d *doors, peer func(string) *tunnel) *tunnel {
	t := &tunnel{name: name, cfg: c, doors: d, peer: peer, flows: newFlows(), changed: make(chan struct{})}
	t.backups.Store(&c.Backups)
	t.upAt.Store(time.Now().UnixNano())
	return t
}

// Run serves one end of a tunnel until ctx ends. It fails at once when a port cannot be opened.
func Run(ctx context.Context, c Config) error {
	return newTunnel("", c, newDoors(), func(string) *tunnel { return nil }).run(ctx)
}

func (t *tunnel) run(ctx context.Context) error {
	c := t.cfg
	if err := c.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	t.ctx = ctx
	var closers []func()
	defer func() {
		cancel()
		for _, f := range closers {
			f()
		}
		if s := t.session(0); s != nil {
			s.Close()
		}
	}()
	enter := func(leave func(), err error) error {
		if err == nil {
			closers = append(closers, leave)
		}
		return err
	}
	if c.Entry {
		for i, f := range c.Forwards {
			lc := &net.ListenConfig{}
			if f.UDP {
				pc, err := lc.ListenPacket(ctx, "udp", f.Listen)
				if err != nil {
					return err
				}
				closers = append(closers, func() { _ = pc.Close() })
				go t.acceptPackets(pc, uint16(i))
				continue
			}
			l, err := lc.Listen(ctx, "tcp", f.Listen)
			if err != nil {
				return err
			}
			closers = append(closers, func() { _ = l.Close() })
			go t.acceptUsers(l, uint16(i))
		}
	}
	if c.Dial != "" {
		if c.uses(pathUDP) {
			d, err := newDialler(c.Secret, c.hop(), func(take taker) (wires, error) {
				return openPorts(ctx, "", 30000+mrand.IntN(30000), dialPorts, take)
			})
			if err != nil {
				return err
			}
			t.udp = d
			defer d.own.Close()
		}
		if err := t.dialPing(ctx, pathPing); err != nil {
			return err
		}
		if t.ping != nil {
			defer t.ping.own.Close()
		}
		if err := t.dialRaw(ctx); err != nil {
			return err
		}
		if t.raw != nil {
			defer t.raw.own.Close()
		}
		if c.uses(pathBack) {
			if err := enter(t.listenHTTPS(c.BackListen, c.BackDomain, rankBack)); err != nil {
				return err
			}
		}
		if c.uses(pathPingBack) && t.failure(pathPing) == "" {
			if err := enter(t.listenPing(c.BackListen, rankPingBack)); err != nil {
				if err = t.without(pathPingBack, err); err != nil {
					return err
				}
			}
		}
		t.serve()
		return nil
	}
	if c.uses(pathUDP) {
		if err := enter(t.listenUDP()); err != nil {
			return err
		}
	}
	if c.uses(pathRaw) {
		if err := enter(t.listenRaw()); err != nil {
			if err = t.without(pathRaw, err); err != nil {
				return err
			}
		}
	}
	if c.uses(pathPing) {
		if err := enter(t.listenPing(c.Listen, rankPing)); err != nil {
			if err = t.without(pathPing, err); err != nil {
				return err
			}
		}
	}
	if c.answersHTTPS() {
		if err := enter(t.listenHTTPS(c.Listen, c.Domain, rankHTTPS)); err != nil {
			return err
		}
	}
	if c.uses(pathBackup) {
		if err := enter(t.listenHTTPS(c.BackupListen, c.Domain, rankBackup)); err != nil {
			return err
		}
	}
	if err := t.dialPing(ctx, pathPingBack); err != nil {
		return err
	}
	if t.ping != nil {
		defer t.ping.own.Close()
	}
	t.serve()
	return nil
}

// serve runs the tunnel until its context ends, and dials when this end has a way of its own to open.
func (t *tunnel) serve() {
	defer t.background()()
	if slices.ContainsFunc([]string{pathHTTPS, pathBackup, pathCDN, pathBack}, func(way string) bool { return t.opens(way) && t.cfg.uses(way) }) ||
		t.udp != nil || t.raw != nil || t.ping != nil {
		t.dial()
		return
	}
	<-t.ctx.Done()
}

// dialPing opens what this end needs to send pings of its own, over the way it opens.
func (t *tunnel) dialPing(ctx context.Context, way string) error {
	if !t.cfg.uses(way) {
		return nil
	}
	d, err := newDialler(t.cfg.Secret, 0, func(take taker) (wires, error) { return openPings(ctx, "", true, take) })
	if err != nil {
		return t.without(way, err)
	}
	t.ping = d
	return nil
}

// background starts what a tunnel does beside its connections; stop waits until its status file is gone.
func (t *tunnel) background() (stop func()) {
	ctx, cancel := context.WithCancel(t.ctx)
	go t.sweep()
	go t.watchUp(ctx)
	reported := make(chan struct{})
	if t.cfg.Status == "" {
		close(reported)
	} else {
		go func() { defer close(reported); t.report(ctx) }()
	}
	return func() { cancel(); <-reported }
}

func (t *tunnel) sweep() {
	tick := time.NewTicker(flowIdle / 4)
	defer tick.Stop()
	for {
		select {
		case <-t.ctx.Done():
			return
		case now := <-tick.C:
			t.flows.sweep(now)
		}
	}
}

// taught sets what a session needs to learn the limit of the line.
func (t *tunnel) taught(s *Session) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.smart, s.dials = t.cfg.Smart, t.cfg.Dial != ""
	s.onTest = func(m testMessage) { t.testSaid(s, m) }
	return s
}

func (t *tunnel) newSession(id [16]byte) *Session {
	if t.cfg.Entry {
		return t.taught(newSession(id, nil, t.packet))
	}
	return t.taught(newSession(id, t.deliver, t.packet))
}

func (t *tunnel) use(s *Session) {
	t.mu.Lock()
	old := t.current
	t.current = s
	close(t.changed)
	t.changed = make(chan struct{})
	t.mu.Unlock()
	if old != nil {
		old.Close()
	}
}

// session gives the session in use, waiting for one when there is none yet.
func (t *tunnel) session(wait time.Duration) *Session {
	var late <-chan time.Time
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		late = timer.C
	}
	for {
		t.mu.Lock()
		s, changed := t.current, t.changed
		t.mu.Unlock()
		if s != nil {
			select {
			case <-s.Done():
			default:
				return s
			}
		}
		if wait <= 0 {
			return nil
		}
		select {
		case <-changed:
		case <-late:
			return nil
		case <-t.ctx.Done():
			return nil
		}
	}
}

// join finds the session a new connection belongs to at the listening end. A new number means that the other
// end started again, so what the old session held is over.
func (t *tunnel) join(h hello, rank int) func(net.Conn) {
	s := t.sessionOf(h)
	if s == nil {
		return nil
	}
	return func(c net.Conn) {
		if host, _, err := net.SplitHostPort(c.RemoteAddr().String()); err == nil {
			t.cameFrom(host)
		}
		s.join(h, rank, c)
	}
}

func (t *tunnel) cameFrom(host string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.came = host
}

func (t *tunnel) known(h hello) bool {
	if s := t.session(0); h.First || s != nil && s.id == h.Session {
		return true
	}
	t.joining.Lock()
	defer t.joining.Unlock()
	return t.proposed != nil && t.proposed.id == h.Session
}

func (t *tunnel) sessionOf(h hello) *Session {
	t.joining.Lock()
	defer t.joining.Unlock()
	if s := t.proposed; s != nil && s.id == h.Session {
		t.proposed = nil
		t.use(s)
		return s
	}
	s := t.session(0)
	if s == nil || s.id != h.Session {
		if !h.First || t.keeps(s, h.Session) {
			return nil
		}
		s = t.newSession(h.Session)
		t.use(s)
		if t.proposed != nil {
			t.proposed.Close()
			t.proposed = nil
		}
		t.say("the other end connected")
	}
	return s
}

// keeps settles which session stays when both ends offered one at about the same time: the higher number at both.
func (t *tunnel) keeps(s *Session, other [16]byte) bool {
	return s != nil && t.cfg.bothWays() && time.Since(s.born) < settleFor && bytes.Compare(s.id[:], other[:]) > 0
}

// offer gives the session to dial for: the one in use, or a new one that the other end does not know yet.
func (t *tunnel) offer() (s *Session, known bool) {
	t.joining.Lock()
	defer t.joining.Unlock()
	if s := t.session(0); s != nil {
		return s, true
	}
	var id [16]byte
	_, _ = rand.Read(id[:])
	t.proposed = t.newSession(id)
	return t.proposed, false
}

// accepted puts a session in use once the other end took it.
func (t *tunnel) accepted(s *Session) {
	t.joining.Lock()
	defer t.joining.Unlock()
	if t.proposed == s {
		t.proposed = nil
	}
	now := t.session(0)
	select {
	case <-s.Done():
		return
	default:
	}
	switch {
	case now == s:
	case t.keeps(now, s.id):
		s.Close()
	default:
		t.use(s)
	}
}

func (t *tunnel) listenHTTPS(addr, domain string, rank int) (leave func(), err error) {
	conf, err := certstore.ServerConfig(t.cfg.Cert, t.cfg.Key)
	if err != nil {
		return nil, err
	}
	g := &httpsGuest{secret: t.cfg.Secret, domain: domain, conf: conf}
	if rank != rankHTTPS || t.cfg.uses(pathHTTPS) {
		g.join = func(h hello) func(net.Conn) { return t.join(h, rank) }
	}
	if rank == rankHTTPS && t.cfg.uses(pathCDN) {
		g.joinCDN = func(h hello) func(io.ReadWriteCloser) {
			if h.Load {
				return answerLoad
			}
			s := t.sessionOf(h)
			if s == nil {
				return nil
			}
			return func(c io.ReadWriteCloser) { s.join(h, rankCDN, c) }
		}
	}
	return t.doors.enterHTTPS(addr, g)
}

func (t *tunnel) listenUDP() (leave func(), err error) {
	first, count, err := t.cfg.udpRange()
	if err != nil {
		return nil, err
	}
	host, _, err := net.SplitHostPort(t.cfg.Listen)
	if err != nil {
		return nil, err
	}
	return t.answer(rankUDP, "udp "+host+" "+t.cfg.UDPPorts, func(ctx context.Context, take taker) (wires, error) {
		return openPorts(ctx, host, first, count, take)
	})
}

func (t *tunnel) listenPing(addr string, rank int) (leave func(), err error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	return t.answer(rank, "ping "+host, func(ctx context.Context, take taker) (wires, error) {
		return openPings(ctx, host, false, take)
	})
}

func (t *tunnel) dialRaw(ctx context.Context) error {
	if !t.cfg.uses(pathRaw) {
		return nil
	}
	d, err := newDialler(t.cfg.Secret, rawHop, func(take taker) (wires, error) {
		return openRaws(ctx, "", 30000+mrand.IntN(30000), rawDialPorts, rawAcks[t.cfg.RawFlags], true, take)
	})
	if err != nil {
		return t.without(pathRaw, err)
	}
	t.raw = d
	return nil
}

func (t *tunnel) listenRaw() (leave func(), err error) {
	first, last, err := ParsePorts(t.cfg.RawPorts)
	if err != nil {
		return nil, err
	}
	host, _, err := net.SplitHostPort(t.cfg.Listen)
	if err != nil {
		return nil, err
	}
	return t.answer(rankRaw, "raw "+host+" "+t.cfg.RawPorts, func(ctx context.Context, take taker) (wires, error) {
		return openRaws(ctx, host, first, last-first+1, 0, false, take)
	})
}

// without goes on with the other ways when a server does not allow the sockets of one.
func (t *tunnel) without(way string, err error) error {
	t.refuse(way, err)
	for _, other := range wayNames {
		if strings.HasPrefix(other, pathPing) && strings.HasPrefix(way, pathPing) {
			continue // a server allows both directions of ping or neither
		}
		if other != way && t.cfg.uses(other) && t.failure(other) == "" {
			t.say(way + " cannot be used: " + err.Error())
			return nil
		}
	}
	return fmt.Errorf("%s cannot be used: %w", way, err)
}

func (t *tunnel) answer(rank int, key string, open func(context.Context, taker) (wires, error)) (leave func(), err error) {
	joined := func(links *linkSet, r *newRoute, packet []byte) {
		if s := t.sessionOf(r.h); s != nil {
			t.cameFrom(r.from.String())
			t.attachLink(s, rank, r, links).link.Receive(packet)
		}
	}
	return t.doors.enterPackets(key, open, &greeter{t.cfg.Secret, t.cfg.hop(), t.known, joined})
}

func (t *tunnel) attachLink(s *Session, rank int, r *newRoute, links *linkSet) *path {
	p := s.joinLink(r.h, rank, func(deliver func(byte, []byte), acked func([]*frame)) *link {
		l := newLink(r.keys, r.rtt, r.send, deliver, acked)
		l.hear = r.hear
		return l
	})
	if rank == rankPing || rank == rankPingBack {
		p.link.atMost(float64(t.cfg.PingMbit) * 1e6 / 8)
	}
	links.add(p.link)
	go func() {
		<-p.gone
		links.remove(p.link)
	}()
	return p
}

// dial keeps a session with its connections until the tunnel stops.
func (t *tunnel) dial() {
	for t.ctx.Err() == nil {
		if t.cfg.Dial == "" { // the other end comes first, so that two sessions rarely cross
			t.session(backWait)
		}
		s, known := t.offer()
		stop := context.AfterFunc(t.ctx, s.Close)
		c := &connections{t: t, s: s}
		c.joined.Store(known)
		var slots sync.WaitGroup
		if t.cfg.Dial != "" {
			c.dialAhead(&slots)
		} else {
			c.dialBack(&slots)
		}
		slots.Wait()
		stop()
		s.Close()
		if !c.joined.Load() {
			t.pause(firstRetry)
		}
	}
}

func (t *tunnel) pause(d time.Duration) {
	select {
	case <-time.After(d):
	case <-t.ctx.Done():
	}
}

// dialAhead opens every way of the end that dials.
func (c *connections) dialAhead(slots *sync.WaitGroup) {
	t := c.t
	c.first, c.backup, c.cdn = t.port(rankHTTPS), t.port(rankBackup), t.port(rankCDN)
	if t.cfg.uses(pathHTTPS) {
		for i := range t.cfg.Connections { // one goes on trying a blocked port, for more would only draw attention
			slots.Go(func() { c.keepWhile(i, &c.first, func() bool { return i == 0 || !c.distrusted(rankHTTPS) }) })
		}
		if t.cfg.Smart {
			for i := t.cfg.Connections; i < min(t.cfg.Connections*moreTimes, maxConnections); i++ {
				slots.Go(func() { c.keepWhile(i, &c.first, c.crowded) })
			}
		}
	}
	if t.cfg.uses(pathBackup) {
		c.keepReady(slots, &c.backup, rankHTTPS+1)
	}
	if t.cfg.uses(pathCDN) {
		c.keepReady(slots, &c.cdn, rankCDN)
	}
	if t.udp != nil {
		first, count, _ := t.cfg.udpRange()
		slots.Go(func() { c.keepLink("UDP", rankUDP, t.udp, first, count) })
	}
	if t.raw != nil {
		first, last, _ := ParsePorts(t.cfg.RawPorts)
		slots.Go(func() { c.keepLink("Raw TCP", rankRaw, t.raw, first, last-first+1) })
	}
	if t.ping != nil {
		slots.Go(func() { c.keepLink("Ping", rankPing, t.ping, 1, 1) })
	}
}

// dialBack opens the ways of the end that otherwise listens.
func (c *connections) dialBack(slots *sync.WaitGroup) {
	t := c.t
	c.next.Store(backPaths)
	c.first = t.port(rankBack)
	if t.cfg.uses(pathBack) {
		c.keepReady(slots, &c.first, rankHTTPS+1)
	}
	if t.ping != nil {
		slots.Go(func() { c.keepLink("Ping from this end", rankPingBack, t.ping, 1, 1) })
	}
}

// keepReady holds a few connections to a port, and all of them while users go over the way from or a worse one.
func (c *connections) keepReady(slots *sync.WaitGroup, to *port, from int) {
	for i := range c.t.cfg.Connections {
		slots.Go(func() { c.keepWhile(i, to, func() bool { return i < backupReady || c.downTo(from) }) })
	}
}

// backAddr is where the other end can be dialled, empty until it is known, and the name to ask for there.
func (t *tunnel) backAddr() (addr, domain string) {
	host, port, _ := net.SplitHostPort(t.cfg.BackDial)
	if host == "" {
		t.mu.Lock()
		host = t.came
		t.mu.Unlock()
	}
	if host == "" {
		return "", ""
	}
	if domain = t.cfg.BackDomain; domain == "" {
		domain = host
	}
	return net.JoinHostPort(host, port), domain
}

// connections are what the dialling end keeps open for one session.
type connections struct {
	t      *tunnel
	s      *Session
	next   atomic.Uint32
	joined atomic.Bool
	usable sync.Once
	// first and backup are the HTTPS ports of the other end.
	first, backup, cdn port
}

type port struct {
	way    string
	rank   int
	addr   func() (addr, domain string)
	dial   func(addr, domain string, h hello) (io.ReadWriteCloser, error) // nil for HTTPS straight to the other end
	failed atomic.Pointer[string]
}

func (c *connections) over() bool {
	select {
	case <-c.s.Done():
		return true
	case <-c.t.ctx.Done():
		return true
	default:
		return false
	}
}

func (c *connections) sleep(d time.Duration) {
	select {
	case <-time.After(d):
	case <-c.s.Done():
	case <-c.t.ctx.Done():
	}
}

// open dials until it has a path; nil means that the session is over.
func (c *connections) open(to *port) *path {
	return c.retry(to.rank, to.way, &to.failed, func(h hello) (*path, error) {
		return c.t.joinPort(c.s, to, h)
	})
}

// port is the HTTPS port that a way leads to.
func (t *tunnel) port(rank int) port {
	fixed := func(addr string) func() (string, string) {
		return func() (string, string) { return addr, t.cfg.Domain }
	}
	switch rank {
	case rankBack:
		return port{way: "HTTPS from this end", rank: rank, addr: t.backAddr}
	case rankBackup:
		return port{way: "HTTPS on the backup port", rank: rank, addr: fixed(t.cfg.BackupDial)}
	case rankCDN:
		return port{way: "CDN", rank: rank, addr: fixed(t.cfg.CDN), dial: func(addr, _ string, h hello) (io.ReadWriteCloser, error) {
			at, _ := cdnAddr(addr)
			edge := t.edges.pick(t.ctx, at, t.cfg.CDNAddresses)
			c, err := dialCDN(t.ctx, edge, addr, t.cfg.Secret, h)
			t.edges.learn(edge, err)
			return c, err
		}}
	}
	return port{way: "HTTPS", rank: rankHTTPS, addr: fixed(t.cfg.Dial)}
}

// joinPort opens one connection to a port for a session.
func (t *tunnel) joinPort(s *Session, to *port, h hello) (*path, error) {
	addr, domain := to.addr()
	if addr == "" {
		return nil, errNoAddress
	}
	var conn io.ReadWriteCloser
	var err error
	if to.dial != nil {
		conn, err = to.dial(addr, domain, h)
	} else {
		conn, err = dialHTTPS(t.ctx, addr, domain, t.cfg.Secret, h)
	}
	if err != nil {
		return nil, err
	}
	return s.join(h, to.rank, conn), nil
}

// joinPackets opens one link over UDP or ping for a session.
func (t *tunnel) joinPackets(s *Session, rank int, d *dialler, first, count int, h hello) (*path, error) {
	addr := t.cfg.Dial
	if rank == rankPingBack {
		addr, _ = t.backAddr()
	}
	if addr == "" {
		return nil, errNoAddress
	}
	host, _, _ := net.SplitHostPort(addr)
	r, err := d.greet(t.ctx, host, first, count, h)
	if err != nil {
		return nil, err
	}
	return t.attachLink(s, rank, r, &d.links), nil
}

func (c *connections) keepLink(way string, rank int, d *dialler, first, count int) {
	var failed atomic.Pointer[string]
	for {
		p := c.retry(rank, way, &failed, func(h hello) (*path, error) {
			return c.t.joinPackets(c.s, rank, d, first, count, h)
		})
		if p == nil {
			return
		}
		<-p.gone
	}
}

func (c *connections) retry(rank int, way string, failed *atomic.Pointer[string], connect func(hello) (*path, error)) *path {
	retry := firstRetry
	for !c.over() {
		h := hello{Session: c.s.id, Path: c.next.Add(1), First: !c.joined.Load()}
		p, err := connect(h)
		if err == nil {
			c.joined.Store(true)
			c.usable.Do(func() { c.t.accepted(c.s) })
			c.t.say(way + " connected")
			failed.Store(nil)
			c.t.refuse(wayName(rank), nil)
			return p
		}
		if errors.Is(err, errSessionGone) {
			c.s.Close()
			return nil
		}
		c.t.refuse(wayName(rank), err)
		if msg, old := err.Error(), failed.Load(); c.t.ctx.Err() == nil && (old == nil || *old != msg) {
			failed.Store(&msg)
			c.t.say(way + " cannot connect: " + msg)
		}
		c.sleep(retry/2 + mrand.N(retry))
		retry = min(retry*2, lastRetry)
	}
	return nil
}

// keepWhile holds a connection to a port open while it is wanted. One that stalls or carried its share is
// replaced before it is let go.
func (c *connections) keepWhile(slot int, to *port, wanted func() bool) {
	for !c.over() {
		if wanted() {
			c.sleep(time.Duration(slot) * 30 * time.Millisecond)
			c.hold(to, wanted)
		}
		c.sleep(slotCheck)
	}
}

// downTo says whether users' data goes over the way of a rank or a worse one.
func (c *connections) downTo(rank int) bool {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.s.level >= rank || c.s.peerLevel >= rank
}

// distrusted says whether a way failed and has to prove itself while another carries the users.
func (c *connections) distrusted(rank int) bool {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.s.trust[rank].need > 0 && c.s.level > rank && c.s.level < ranks
}

// crowded says whether the limit of the line is so small that each connection has to go soon.
func (c *connections) crowded() bool {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.s.learner.limit > 0 && c.s.learner.limit < moreBelow
}

func (c *connections) hold(to *port, wanted func() bool) {
	p := c.open(to)
	share := c.share()
	for p != nil {
		select {
		case <-p.gone:
			p, share = c.open(to), c.share()
			continue
		case <-time.After(slotCheck):
		}
		if !wanted() {
			c.s.Retire(p)
			return
		}
		c.s.mu.Lock()
		worn := c.s.spentShare(p, time.Now()) || share > 0 && p.bytes > share
		c.s.mu.Unlock()
		if worn && c.distrusted(to.rank) { // it froze like the ones before, so the next try waits
			c.s.Retire(p)
			c.sleep(blockedPause)
			p, share = c.open(to), c.share()
			continue
		}
		if worn {
			old := p
			p, share = c.open(to), c.share()
			c.s.Retire(old)
		}
	}
}

// share is how many bytes a connection may carry, different each time so that the size is no mark.
func (c *connections) share() int64 {
	if c.t.cfg.RotateMB == 0 {
		return 0
	}
	mb := int64(c.t.cfg.RotateMB) << 20
	return mb*3/4 + mrand.Int64N(mb/4+1)
}

func (t *tunnel) say(msg string) {
	if t.cfg.Name != "" {
		msg = t.cfg.Name + ": " + msg
	}
	fmt.Fprintln(os.Stdout, time.Now().Format("2006/01/02 15:04:05"), msg)
}
