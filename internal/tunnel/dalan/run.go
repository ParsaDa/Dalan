package dalan

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	mrand "math/rand/v2"
	"net"
	"net/http"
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
)

type tunnel struct {
	cfg   Config
	ctx   context.Context
	flows *flows
	udp   *dialler
	ping  *dialler

	mu      sync.Mutex
	current *Session
	joining sync.Mutex
	changed chan struct{}
}

// Run serves one end of a tunnel until ctx ends. It fails at once when a port cannot be opened.
func Run(ctx context.Context, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	t := &tunnel{cfg: c, ctx: ctx, flows: newFlows(), changed: make(chan struct{})}
	var closers []func() error
	defer func() {
		cancel()
		for _, f := range closers {
			_ = f()
		}
		if s := t.session(0); s != nil {
			s.Close()
		}
	}()
	if c.Entry {
		for i, f := range c.Forwards {
			lc := &net.ListenConfig{}
			if f.UDP {
				pc, err := lc.ListenPacket(ctx, "udp", f.Listen)
				if err != nil {
					return err
				}
				closers = append(closers, pc.Close)
				go t.acceptPackets(pc, uint16(i))
				continue
			}
			l, err := lc.Listen(ctx, "tcp", f.Listen)
			if err != nil {
				return err
			}
			closers = append(closers, l.Close)
			go t.acceptUsers(l, uint16(i))
		}
	}
	go t.sweep()
	if c.Status != "" {
		reported := make(chan struct{})
		go func() { defer close(reported); t.report() }()
		defer func() { cancel(); <-reported }()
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
		t.dial()
		return nil
	}
	if c.uses(pathUDP) {
		stop, err := t.listenUDP()
		if err != nil {
			return err
		}
		defer stop()
	}
	if c.uses(pathPing) {
		stop, err := t.listenPing()
		if err == nil {
			defer stop()
		} else if err = t.withoutPing(err); err != nil {
			return err
		}
	}
	if !c.uses(pathHTTPS) {
		<-ctx.Done()
		return nil
	}
	conf, err := certstore.ServerConfig(c.Cert, c.Key)
	if err != nil {
		return err
	}
	l, err := (&net.ListenConfig{Control: tuneSocket}).Listen(ctx, "tcp", c.Listen)
	if err != nil {
		return err
	}
	srv := newHTTPSServer(c.Secret, conf, t.join)
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	if err := srv.ServeTLS(l, "", ""); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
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
func (t *tunnel) join(h hello) func(net.Conn) {
	s := t.sessionOf(h)
	if s == nil {
		return nil
	}
	return func(c net.Conn) { s.Attach(h.Path, c) }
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
		say("the other end connected")
	}
	return s
}

func (t *tunnel) listenUDP() (stop func(), err error) {
	first, count, err := t.cfg.udpRange()
	if err != nil {
		return nil, err
	}
	host, _, err := net.SplitHostPort(t.cfg.Listen)
	if err != nil {
		return nil, err
	}
	return t.answer(rankUDP, func(take taker) (wires, error) { return openPorts(t.ctx, host, first, count, take) })
}

func (t *tunnel) listenPing() (stop func(), err error) {
	host, _, err := net.SplitHostPort(t.cfg.Listen)
	if err != nil {
		return nil, err
	}
	return t.answer(rankPing, func(take taker) (wires, error) { return openPings(t.ctx, host, false, take) })
}

// withoutPing goes on with the other ways when a server does not allow raw sockets.
func (t *tunnel) withoutPing(err error) error {
	if !t.cfg.uses(pathHTTPS) && !t.cfg.uses(pathUDP) {
		return fmt.Errorf("ping cannot be used: %w", err)
	}
	say("ping cannot be used: " + err.Error())
	return nil
}

func (t *tunnel) answer(rank int, open func(taker) (wires, error)) (stop func(), err error) {
	u, err := newAnswerer(t.cfg.Secret, t.cfg.hop(), open, t.known, func(links *linkSet, r *newRoute, packet []byte) {
		if s := t.sessionOf(r.h); s != nil {
			t.attachLink(s, rank, r, links).link.Receive(packet)
		}
	})
	if err != nil {
		return nil, err
	}
	return u.own.Close, nil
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
		var slots sync.WaitGroup
		if t.cfg.uses(pathHTTPS) {
			for i := range t.cfg.Connections {
				slots.Go(func() { c.keep(i) })
			}
			if t.cfg.Smart {
				for i := t.cfg.Connections; i < min(t.cfg.Connections*moreTimes, maxConnections); i++ {
					slots.Go(func() { c.keepExtra(i) })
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
func (c *connections) open() *path {
	return c.retry("HTTPS", &c.failed, func(h hello) (*path, error) {
		conn, err := dialHTTPS(c.t.ctx, c.t.cfg.Dial, c.t.cfg.Domain, c.t.cfg.Secret, h)
		if err != nil {
			return nil, err
		}
		return c.s.Attach(h.Path, conn), nil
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
			say(way + " connected to " + c.t.cfg.Dial)
			failed.Store(nil)
			return p
		}
		if errors.Is(err, errSessionGone) {
			c.s.Close()
			return nil
		}
		if msg, old := err.Error(), failed.Load(); c.t.ctx.Err() == nil && (old == nil || *old != msg) {
			failed.Store(&msg)
			say(way + " cannot connect: " + msg)
		}
		c.sleep(retry/2 + mrand.N(retry))
		retry = min(retry*2, lastRetry)
	}
	return nil
}

// keep holds one connection open. One that stalls or carried its share is replaced before it is let go.
func (c *connections) keep(slot int) {
	c.sleep(time.Duration(slot) * 30 * time.Millisecond)
	c.hold(func() bool { return true })
}

// keepExtra holds one more connection while the limit of the line is so small that each has to go soon.
func (c *connections) keepExtra(slot int) {
	for !c.over() {
		if c.crowded() {
			c.sleep(time.Duration(slot) * 30 * time.Millisecond)
			c.hold(c.crowded)
		}
		c.sleep(slotCheck)
	}
}

func (c *connections) crowded() bool {
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	return c.s.learner.limit > 0 && c.s.learner.limit < moreBelow
}

func (c *connections) hold(wanted func() bool) {
	p := c.open()
	share := c.share()
	for p != nil {
		select {
		case <-p.gone:
			p, share = c.open(), c.share()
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
			p, share = c.open(), c.share()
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

func say(msg string) { fmt.Fprintln(os.Stdout, time.Now().Format("2006/01/02 15:04:05"), msg) }
