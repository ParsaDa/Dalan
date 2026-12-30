package speedtest

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

// LinkServerID marks a result measured on the link to a tunnel's exit server, not against speedtest.net.
const LinkServerID = "link"

const (
	linkPing     byte = 'p'
	linkDownload byte = 'd'
	linkUpload   byte = 'u'
	// linkCounted is an upload whose receiver reports, every tick, how many bytes really arrived.
	linkCounted byte = 'U'

	linkMaxSession = 40 * time.Second
	// linkMaxPings is longer, since a game test runs for minutes.
	linkMaxPings = 6 * time.Minute
	linkMaxConns = 64
)

// linkPingWait is how long one ping may wait for its echo; a variable so a test can shorten it.
var linkPingWait = 5 * time.Second

// A new tunnel is connected before its exit end is ready: the exit's Xray picks up the relay inbound on its
// next restart pass, up to 30s later. The test keeps trying that long before it blames the exit end.
var (
	linkReadyWait  = 45 * time.Second
	linkRetryEvery = time.Second
)

// ErrNoAnswer marks a link speed test that failed because the exit server's responder gave no answer.
var ErrNoAnswer = errors.New("the exit server gave no answer to the speed test")

type noAnswer struct{ msg string }

func (n noAnswer) Error() string        { return n.msg }
func (n noAnswer) Is(target error) bool { return target == ErrNoAnswer }

const needsDalan = "the exit server must run a Dalan version with the link speed test"

// ServeLink answers speed tests on ln until ctx ends: one command byte, then echoes (ping), sends (download)
// or discards (upload) until the client hangs up or the session limit passes.
func ServeLink(ctx context.Context, ln net.Listener) {
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	slots := make(chan struct{}, linkMaxConns)
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
		default:
			_ = conn.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			serveLinkConn(ctx, conn)
		}()
	}
}

func serveLinkConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(linkMaxSession))
	var cmd [1]byte
	if _, err := io.ReadFull(conn, cmd[:]); err != nil {
		return
	}
	if cmd[0] == linkPing || cmd[0] == linkGame {
		_ = conn.SetDeadline(time.Now().Add(linkMaxPings))
	}
	switch cmd[0] {
	case linkPing:
		var b [1]byte
		for {
			if _, err := io.ReadFull(conn, b[:]); err != nil {
				return
			}
			if _, err := conn.Write(b[:]); err != nil {
				return
			}
		}
	case linkDownload:
		// Some tunnels pass a hang-up on as the end of the client's side alone, which a writer never sees.
		go func() {
			_, _ = io.Copy(io.Discard, conn)
			dropQueued(conn)
			_ = conn.Close()
		}()
		chunk := randomChunk()
		for {
			if _, err := conn.Write(chunk); err != nil {
				return
			}
		}
	case linkUpload:
		_, _ = io.Copy(io.Discard, conn)
	case linkCounted:
		serveCounted(conn)
	case linkGame:
		serveGame(ctx, conn)
	}
}

// dropQueued makes the next Close throw away what the kernel still holds, which can be megabytes per connection
// that would fill the tunnel after the test has moved on.
func dropQueued(conn net.Conn) {
	if c, ok := conn.(*net.TCPConn); ok {
		_ = c.SetLinger(0)
	}
}

// serveCounted answers with the running total at once and then every tick, as 8 big-endian bytes.
func serveCounted(conn net.Conn) {
	var got atomic.Int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64<<10)
		for {
			n, err := conn.Read(buf)
			got.Add(int64(n))
			if err != nil {
				return
			}
		}
	}()
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		if err := binary.Write(conn, binary.BigEndian, got.Load()); err != nil {
			_ = conn.Close()
			<-done
			return
		}
		select {
		case <-done:
			return
		case <-ticker.C:
		}
	}
}

// dialLink opens a session with the exit end's responder; release closes it when ctx ends or the caller is done.
func dialLink(ctx context.Context, cfg Config, cmd byte) (net.Conn, func(), error) {
	dial := cfg.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: probeTimeout}).DialContext
	}
	conn, err := dial(ctx, "tcp", cfg.LinkAddr)
	if err != nil {
		return nil, nil, noAnswer{fmt.Sprintf("the exit server does not answer the speed test (%s): %v", needsDalan, err)}
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	release := func() { stop(); _ = conn.Close() }
	if _, err := conn.Write([]byte{cmd}); err != nil {
		release()
		return nil, nil, noAnswer{fmt.Sprintf("the exit server does not answer the speed test (%s): %v", needsDalan, err)}
	}
	return conn, release, nil
}

// EchoRequest opens a ping session with the responder and asks for one echo, which is a single byte.
var EchoRequest = []byte{linkPing, 0}

// connectLink waits for the exit end to answer and measures the idle ping to it.
func connectLink(ctx context.Context, cfg Config, emit func(Update)) (target, error) {
	server := SpeedtestServer{ID: LinkServerID, Name: "tunnel link", Host: cfg.LinkAddr}
	emit(Update{Phase: PhaseConnect, Server: server})
	samples, err := pingsWhenReady(ctx, cfg, emit)
	if err != nil {
		return target{}, err
	}
	upload := countedUpload(cfg)
	if !exitCounts(ctx, cfg) {
		upload = linkWorker(cfg, linkUpload)
	}
	pinger := &linkPinger{cfg: cfg}
	return target{
		server: server, idlePings: samples, ping: pinger.ping, releasePingers: pinger.close,
		download: linkWorker(cfg, linkDownload), upload: upload,
	}, nil
}

// exitCounts asks whether the exit end counts uploads itself; one older than 0.8.1 hangs up on the question.
func exitCounts(ctx context.Context, cfg Config) bool {
	conn, release, err := dialLink(ctx, cfg, linkCounted)
	if err != nil {
		return false
	}
	defer release()
	_ = conn.SetReadDeadline(time.Now().Add(linkPingWait))
	var total int64
	return binary.Read(conn, binary.BigEndian, &total) == nil
}

// pingsWhenReady retries the first ping session while the exit end gives no answer, up to cfg.ReadyWait.
func pingsWhenReady(ctx context.Context, cfg Config, emit func(Update)) ([]float64, error) {
	started := time.Now()
	for {
		samples, err := linkPings(ctx, cfg, func(ms float64) { emit(Update{Phase: PhasePing, PingMs: ms}) })
		waited := time.Since(started)
		if err == nil || !errors.Is(err, ErrNoAnswer) || waited+linkRetryEvery >= cfg.ReadyWait {
			if err != nil && errors.Is(err, ErrNoAnswer) {
				err = noAnswer{fmt.Sprintf("%v; kept trying for %s", err, cfg.ReadyWait)}
			}
			return samples, err
		}
		emit(Update{Phase: PhaseConnect, Progress: waited.Seconds() / cfg.ReadyWait.Seconds()})
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(linkRetryEvery):
		}
	}
}

func linkPings(ctx context.Context, cfg Config, each func(float64)) ([]float64, error) {
	conn, release, err := dialLink(ctx, cfg, linkPing)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	defer release()
	// The first echo also pays for the connection a tunnel opens behind this one, so it is not a ping.
	if _, err := echo(conn); err != nil {
		return nil, linkErr(ctx, err)
	}
	samples := make([]float64, 0, cfg.PingSamples)
	for len(samples) < cfg.PingSamples {
		ms, err := echo(conn)
		if err != nil {
			return nil, linkErr(ctx, err)
		}
		samples = append(samples, ms)
		each(ms)
	}
	return samples, nil
}

func echo(conn net.Conn) (float64, error) {
	var b [1]byte
	_ = conn.SetDeadline(time.Now().Add(linkPingWait))
	start := time.Now()
	if _, err := conn.Write(b[:]); err != nil {
		return 0, err
	}
	if _, err := io.ReadFull(conn, b[:]); err != nil {
		return 0, err
	}
	return float64(time.Since(start).Microseconds()) / 1000, nil
}

// linkPinger keeps one ping session open across the pings taken under load, and opens it again if it drops.
type linkPinger struct {
	cfg     Config
	conn    net.Conn
	release func()
}

func (p *linkPinger) ping(ctx context.Context) (float64, error) {
	if p.conn == nil {
		conn, release, err := dialLink(ctx, p.cfg, linkPing)
		if err != nil {
			return 0, err
		}
		p.conn, p.release = conn, release
	}
	ms, err := echo(p.conn)
	if err != nil {
		p.close()
	}
	return ms, err
}

func (p *linkPinger) close() {
	if p.conn != nil {
		p.release()
		p.conn = nil
	}
}

func linkErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return noAnswer{fmt.Sprintf("the exit server accepted the speed test but sent no reply in %s (%s)", linkPingWait, needsDalan)}
	}
	return noAnswer{fmt.Sprintf("the exit server closed the connection to the speed test, so nothing listens for it there (%s): %v", needsDalan, err)}
}

// linkWorker moves bytes over sessions with the responder: reads for a download, writes for an upload.
func linkWorker(cfg Config, cmd byte) worker {
	chunk := randomChunk()
	return func(ctx context.Context, moved *atomic.Int64) {
		buf := make([]byte, 64<<10)
		for ctx.Err() == nil {
			conn, release, err := dialLink(ctx, cfg, cmd)
			if err != nil {
				pause(ctx)
				continue
			}
			for {
				var n int
				if cmd == linkDownload {
					n, err = conn.Read(buf)
				} else {
					n, err = conn.Write(chunk)
				}
				moved.Add(int64(n))
				if err != nil {
					break
				}
			}
			release()
			pause(ctx)
		}
	}
}

// countedUpload adds only the bytes the exit end says it received, so data still sitting in the buffers of
// the tunnel does not count as sent.
func countedUpload(cfg Config) worker {
	chunk := randomChunk()
	return func(ctx context.Context, moved *atomic.Int64) {
		for ctx.Err() == nil {
			conn, release, err := dialLink(ctx, cfg, linkCounted)
			if err != nil {
				pause(ctx)
				continue
			}
			go func() {
				for {
					if _, err := conn.Write(chunk); err != nil {
						release()
						return
					}
				}
			}()
			var last, total int64
			for binary.Read(conn, binary.BigEndian, &total) == nil {
				moved.Add(total - last)
				last = total
			}
			release()
			pause(ctx)
		}
	}
}
