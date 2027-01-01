package dnstunnel

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// halfOpen is how long the other direction of a stream may go on after one has ended.
const halfOpen = 30 * time.Second

// entry takes the streams of Xray and sends each through the engine that does better now.
type entry struct {
	cfg      Config
	pace     timing
	pool     *pool
	carriers []*carrier
	vay      *vayEngine
	master   *masterEngine
	listener net.Listener
	busy     sync.WaitGroup
	stop     context.CancelFunc
}

func startEntry(ctx context.Context, cfg Config, pace timing) (*entry, error) {
	l, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.Relay)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	e := &entry{cfg: cfg, pace: pace, pool: newPool(cfg, pace), listener: l, stop: stop}
	log := slog.New(slog.DiscardHandler)
	if cfg.VayDomain != "" {
		e.vay = &vayEngine{cfg: cfg, log: log}
		e.carriers = append(e.carriers, &carrier{id: EngineVay, dial: e.vay.dial})
	}
	if cfg.MasterDomain != "" {
		e.master = &masterEngine{cfg: cfg, log: slog.Default().With("tunnel", cfg.Name)}
		e.carriers = append(e.carriers, &carrier{id: EngineMaster, dial: e.master.dial})
	}
	e.busy.Go(func() { e.pool.Run(ctx) })
	e.busy.Go(func() { e.follow(ctx) })
	for _, c := range e.carriers {
		e.busy.Go(func() {
			for ctx.Err() == nil {
				c.check(ctx, pace.health)
				pause := pace.health
				if !c.isUp() {
					pause /= 5
				}
				wait(ctx, pause)
			}
		})
	}
	e.busy.Go(func() {
		<-ctx.Done()
		l.Close()
	})
	e.busy.Go(func() {
		for {
			c, err := l.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err != nil {
				wait(ctx, 50*time.Millisecond)
				continue
			}
			go e.serve(ctx, c)
		}
	})
	return e, nil
}

func (e *entry) Close() {
	e.stop()
	e.busy.Wait()
	if e.vay != nil {
		e.vay.close()
	}
	if e.master != nil {
		e.master.close()
	}
}

// follow gives the engines the resolvers that the pool finds.
func (e *entry) follow(ctx context.Context) {
	tick := time.NewTicker(e.pace.health)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.pool.changed:
		case <-tick.C:
		}
		set := e.pool.Set()
		if e.vay != nil {
			e.vay.use(set)
		}
		if e.master != nil {
			c := e.carrier(EngineMaster)
			e.master.use(ctx, set, c.isUp(), c.streams.Load() == 0, e.pace.health)
		}
	}
}

func (e *entry) carrier(id string) *carrier {
	for _, c := range e.carriers {
		if c.id == id {
			return c
		}
	}
	return nil
}

// order puts the engines in the order to try. Each that works gets a share of the streams like its speed, so
// both stay measured and a resolver that slows one of them down is noticed.
func (e *entry) order() []*carrier {
	var up, down []*carrier
	for _, c := range e.carriers {
		if c.isUp() {
			up = append(up, c)
		} else {
			down = append(down, c)
		}
	}
	if len(up) == 2 && rand.Float64() >= share(up[0].weight(), up[1].weight()) {
		up[0], up[1] = up[1], up[0]
	}
	return append(up, down...)
}

// share is the part of the streams for the first of two speeds, never less than a tenth.
func share(a, b float64) float64 {
	if a <= 0 || b <= 0 {
		return 0.5
	}
	return min(max(a/(a+b), 0.1), 0.9)
}

func (e *entry) serve(ctx context.Context, user net.Conn) {
	defer user.Close()
	defer context.AfterFunc(ctx, func() { user.Close() })()
	for _, c := range e.order() {
		dialCtx, cancel := context.WithTimeout(ctx, handshakeTimeout)
		conn, err := c.dial(dialCtx)
		cancel()
		if err != nil {
			continue
		}
		defer conn.Close()
		defer context.AfterFunc(ctx, func() { conn.Close() })()
		c.streams.Add(1)
		defer c.streams.Add(-1)
		m := &meter{c: c}
		join(user, conn, m.sent, m.received)
		c.learnRate(m.bytes.Load(), m.active())
		return
	}
}

// meter sees how fast a stream received while something was coming.
type meter struct {
	c         *carrier
	bytes     atomic.Int64
	last, sum atomic.Int64 // milliseconds
}

func (m *meter) sent(n int) { m.c.upBytes.Add(int64(n)) }

func (m *meter) received(n int) {
	now := time.Now().UnixMilli()
	m.c.down.Add(int64(n))
	m.c.lastByte.Store(now)
	if gap := now - m.last.Swap(now); gap < 1000 { // a longer one is a pause of the user
		m.sum.Add(gap)
		m.bytes.Add(int64(n))
	}
}

func (m *meter) active() time.Duration { return time.Duration(m.sum.Load()) * time.Millisecond }

// join copies both ways between a and b until both have ended, or one has and the other goes on for too long.
func join(a, b io.ReadWriteCloser, sent, received func(int)) {
	ended := make(chan struct{}, 2)
	pipe := func(dst io.WriteCloser, src io.Reader, count func(int)) {
		defer func() { ended <- struct{}{} }()
		buf := make([]byte, 32<<10)
		for {
			n, err := src.Read(buf)
			if n > 0 {
				if count != nil {
					count(n)
				}
				if _, werr := dst.Write(buf[:n]); werr != nil {
					a.Close()
					b.Close()
					return
				}
			}
			if err != nil {
				if half, ok := dst.(interface{ CloseWrite() error }); ok && errors.Is(err, io.EOF) {
					_ = half.CloseWrite()
				} else {
					a.Close()
					b.Close()
				}
				return
			}
		}
	}
	go pipe(b, a, sent)
	go pipe(a, b, received)
	<-ended
	t := time.NewTimer(halfOpen)
	defer t.Stop()
	select {
	case <-ended:
	case <-t.C:
		a.Close()
		b.Close()
		<-ended
	}
	a.Close()
	b.Close()
}
