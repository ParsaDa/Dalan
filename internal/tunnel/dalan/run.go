package dalan

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"net"
	"os"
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
)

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

	mu      sync.Mutex
	current *Session
	joining sync.Mutex
	changed chan struct{}
	// upAt is when the tunnel last carried data, in Unix nanoseconds.
	upAt atomic.Int64
	// backups can change while the tunnel runs.
	backups atomic.Pointer[[]string]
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
		if c.uses(pathPing) {
			d, err := newDialler(c.Secret, 0, func(take taker) (wires, error) { return openPings(ctx, "", true, take) })
			if err == nil {
				t.ping = d
				defer d.own.Close()
			} else if err = t.withoutPing(err); err != nil {
				return err
			}
		}
		defer t.background()()
		t.dial()
		return nil
	}
	if c.uses(pathUDP) {
		if err := enter(t.listenUDP()); err != nil {
			return err
		}
	}
	if c.uses(pathPing) {
		if err := enter(t.listenPing()); err != nil {
			if err = t.withoutPing(err); err != nil {
				return err
			}
		}
	}
	if c.uses(pathHTTPS) {
		if err := enter(t.listenHTTPS(c.Listen, rankHTTPS)); err != nil {
			return err
		}
	}
	if c.uses(pathBackup) {
		if err := enter(t.listenHTTPS(c.BackupListen, rankBackup)); err != nil {
			return err
		}
	}
	defer t.background()()
	<-ctx.Done()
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
	return func(c net.Conn) { s.Attach(h.Path, rank, c) }
}

func (t *tunnel) known(h hello) bool {
	s := t.session(0)
	return h.First || s != nil && s.id == h.Session
}

func (t *tunnel) sessionOf(h hello) *Session {
	t.joining.Lock()
	defer t.joining.Unlock()
	s := t.session(0)
	if s == nil || s.id != h.Session {
		if !h.First {
			return nil
		}
		s = t.newSession(h.Session)
		t.use(s)
		t.say("the other end connected")
	}
	return s
}

func (t *tunnel) listenHTTPS(addr string, rank int) (leave func(), err error) {
	conf, err := certstore.ServerConfig(t.cfg.Cert, t.cfg.Key)
	if err != nil {
		return nil, err
	}
	return t.doors.enterHTTPS(addr, &httpsGuest{
		secret: t.cfg.Secret, domain: t.cfg.Domain, conf: conf,
		join: func(h hello) func(net.Conn) { return t.join(h, rank) },
	})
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

func (t *tunnel) listenPing() (leave func(), err error) {
	host, _, err := net.SplitHostPort(t.cfg.Listen)
	if err != nil {
		return nil, err
	}
	return t.answer(rankPing, "ping "+host, func(ctx context.Context, take taker) (wires, error) {
		return openPings(ctx, host, false, take)
	})
}

// withoutPing goes on with the other ways when a server does not allow raw sockets.
func (t *tunnel) withoutPing(err error) error {
	if !t.cfg.uses(pathHTTPS) && !t.cfg.uses(pathUDP) {
		return fmt.Errorf("ping cannot be used: %w", err)
	}
	t.say("ping cannot be used: " + err.Error())
	return nil
}

func (t *tunnel) answer(rank int, key string, open func(context.Context, taker) (wires, error)) (leave func(), err error) {
	joined := func(links *linkSet, r *newRoute, packet []byte) {
		if s := t.sessionOf(r.h); s != nil {
			t.attachLink(s, rank, r, links).link.Receive(packet)
		}
	}
	return t.doors.enterPackets(key, open, &greeter{t.cfg.Secret, t.cfg.hop(), t.known, joined})
}

func (t *tunnel) attachLink(s *Session, rank int, r *newRoute, links *linkSet) *path {
	p := s.AttachLink(r.h.Path, rank, func(deliver func(byte, []byte), acked func([]*frame)) *link {
		return newLink(r.keys, r.rtt, r.send, deliver, acked)
	})
	if rank == rankPing {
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
		var id [16]byte
		_, _ = rand.Read(id[:])
		s := t.newSession(id)
		stop := context.AfterFunc(t.ctx, s.Close)
		c := &connections{t: t, s: s}
		c.first = port{way: "HTTPS", rank: rankHTTPS, addr: t.cfg.Dial}
		c.backup = port{way: "HTTPS on the backup port", rank: rankBackup, addr: t.cfg.BackupDial}
		var slots sync.WaitGroup
		if t.cfg.uses(pathHTTPS) {
			for i := range t.cfg.Connections {
				slots.Go(func() { c.keep(i) })
			}
			if t.cfg.uses(pathBackup) {
				for i := range t.cfg.Connections {
					slots.Go(func() { c.keepWhile(i, &c.backup, func() bool { return i < backupReady || c.firstBlocked() }) })
				}
			}
			if t.cfg.Smart {
				for i := t.cfg.Connections; i < min(t.cfg.Connections*moreTimes, maxConnections); i++ {
					slots.Go(func() { c.keepWhile(i, &c.first, c.crowded) })
				}
			}
		}
		if t.udp != nil {
			first, count, _ := t.cfg.udpRange()
			slots.Go(func() { c.keepLink("UDP", rankUDP, t.udp, first, count) })
		}
		if t.ping != nil {
			slots.Go(func() { c.keepLink("Ping", rankPing, t.ping, 1, 1) })
		}
		slots.Wait()
		stop()
		s.Close()
	}
}

// connections are what the dialling end keeps open for one session.
type connections struct {
	t      *tunnel
	s      *Session
	next   atomic.Uint32
	joined atomic.Bool
	usable sync.Once
	// first and backup are the HTTPS ports of the other end.
	first, backup port
}

type port struct {
	way, addr string
	rank      int
	failed    atomic.Pointer[string]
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
	return c.retry(to.way, &to.failed, func(h hello) (*path, error) {
		conn, err := dialHTTPS(c.t.ctx, to.addr, c.t.cfg.Domain, c.t.cfg.Secret, h)
		if err != nil {
			return nil, err
		}
		return c.s.Attach(h.Path, to.rank, conn), nil
	})
}

func (c *connections) keepLink(way string, rank int, d *dialler, first, count int) {
	host, _, _ := net.SplitHostPort(c.t.cfg.Dial)
	var failed atomic.Pointer[string]
	for {
		p := c.retry(way, &failed, func(h hello) (*path, error) {
			r, err := d.greet(c.t.ctx, host, first, count, h)
			if err != nil {
				return nil, err
			}
			return c.t.attachLink(c.s, rank, r, &d.links), nil
		})
		if p == nil {
			return
		}
		<-p.gone
	}
}

func (c *connections) retry(way string, failed *atomic.Pointer[string], connect func(hello) (*path, error)) *path {
	retry := firstRetry
	for !c.over() {
		h := hello{Session: c.s.id, Path: c.next.Add(1), First: !c.joined.Load()}
		p, err := connect(h)
		if err == nil {
			c.joined.Store(true)
			c.usable.Do(func() { c.t.use(c.s) })
			c.t.say(way + " connected")
			failed.Store(nil)
			return p
		}
		if errors.Is(err, errSessionGone) {
			c.s.Close()
			return nil
		}
		if msg, old := err.Error(), failed.Load(); c.t.ctx.Err() == nil && (old == nil || *old != msg) {
			failed.Store(&msg)
			c.t.say(way + " cannot connect: " + msg)
		}
		c.sleep(retry/2 + mrand.N(retry))
		retry = min(retry*2, lastRetry)
	}
	return nil
}

// keep holds one connection open. One that stalls or carried its share is replaced before it is let go.
func (c *connections) keep(slot int) {
	c.sleep(time.Duration(slot) * 30 * time.Millisecond)
	c.hold(&c.first, func() bool { return true })
}

// keepWhile holds one more connection to a port while it is wanted.
func (c *connections) keepWhile(slot int, to *port, wanted func() bool) {
	for !c.over() {
		if wanted() {
			c.sleep(time.Duration(slot) * 30 * time.Millisecond)
			c.hold(to, wanted)
		}
		c.sleep(slotCheck)
	}
}

// firstBlocked says whether the users' data has left the first HTTPS port.
func (c *connections) firstBlocked() bool {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.s.level > rankHTTPS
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
