package speedtest

import (
	"context"
	"io"
	"net"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
)

// wayEcho is one echo over the tunnel; answered gets its time, or stays empty when the echo never came back.
type wayEcho struct {
	sent     time.Time
	answered chan time.Duration
}

// wait gives up on an echo as late as a ping would. An answer that is already here counts however late it is read.
func (e wayEcho) wait(ctx context.Context) (time.Duration, bool) {
	select {
	case took := <-e.answered:
		return took, took <= gameping.AnswerWait
	default:
	}
	timer := time.NewTimer(time.Until(e.sent.Add(gameping.AnswerWait)))
	defer timer.Stop()
	select {
	case took := <-e.answered:
		return took, took <= gameping.AnswerWait
	case <-timer.C:
	case <-ctx.Done():
	}
	return 0, false
}

// waySession sends echoes without waiting for the ones before, since a tunnel can be slower than the gap.
type waySession struct {
	conn    net.Conn
	pending chan wayEcho
}

func (s *waySession) read() {
	defer s.conn.Close()
	var b [1]byte
	for e := range s.pending {
		if _, err := io.ReadFull(s.conn, b[:]); err != nil {
			return
		}
		e.answered <- time.Since(e.sent)
	}
}

// wayEchoes sends one echo over the tunnel every gap until ctx ends, and opens the session again when it drops.
func wayEchoes(ctx context.Context, cfg Config, first net.Conn, gap time.Duration) <-chan wayEcho {
	out := make(chan wayEcho, MaxExitPings)
	opened := make(chan net.Conn, 1)
	opened <- first
	go func() {
		defer close(out)
		var session *waySession
		drop := func() {
			if session != nil {
				close(session.pending)
				_ = session.conn.Close()
				session = nil
			}
		}
		defer drop()
		ticker := time.NewTicker(gap)
		defer ticker.Stop()
		for {
			select {
			case conn := <-opened:
				session = &waySession{conn: conn, pending: make(chan wayEcho, MaxExitPings)}
				go session.read()
			default:
			}
			e := wayEcho{sent: time.Now(), answered: make(chan time.Duration, 1)}
			if session != nil {
				session.pending <- e
				if _, err := session.conn.Write([]byte{0}); err != nil {
					drop()
					go reopen(ctx, cfg, opened)
				}
			}
			select {
			case <-ctx.Done():
				return
			case out <- e:
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return out
}

// reopen keeps trying: until it works, the echoes sent meanwhile count as lost, as a match would lose them.
func reopen(ctx context.Context, cfg Config, opened chan<- net.Conn) {
	for ctx.Err() == nil {
		if conn, _, err := dialLink(ctx, cfg, linkPing); err == nil {
			opened <- conn
			return
		}
		pause(ctx)
	}
}
