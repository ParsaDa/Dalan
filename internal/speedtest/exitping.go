package speedtest

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
)

// linkGame asks the exit end to ping one of the given addresses and stream every echo back.
const linkGame byte = 'g'

const (
	// MaxExitPings and minExitGap bound what one session makes the exit server send.
	MaxExitPings   = 3200
	minExitGap     = 100 * time.Millisecond
	maxPingAddrs   = 16
	maxPingRequest = 1 << 10
)

// ErrExitTooOld means the exit server runs a Dalan that cannot ping game servers.
var ErrExitTooOld = errors.New("the exit server runs an older Dalan, which cannot ping game servers; update it")

type exitPingRequest struct {
	Addrs []netip.Addr `json:"addrs"`
	Count int          `json:"count"`
	GapMs int          `json:"gapMs"`
}

// exitPingLine is one line of the answer: an echo, or how the session ended.
type exitPingLine struct {
	Trip   *gameping.Trip `json:"trip,omitempty"`
	Target string         `json:"target,omitempty"`
	Silent bool           `json:"silent,omitempty"`
	Error  string         `json:"error,omitempty"`
}

func (r exitPingRequest) check() error {
	if len(r.Addrs) == 0 || len(r.Addrs) > maxPingAddrs || r.Count < 1 || r.Count > MaxExitPings ||
		time.Duration(r.GapMs)*time.Millisecond < minExitGap {
		return errors.New("the ping request is out of range")
	}
	for _, a := range r.Addrs {
		if !Pingable(a) {
			return fmt.Errorf("%s is not a public address", a)
		}
	}
	return nil
}

// Pingable keeps pings to the public internet, since a tunnel's users can reach the responder too.
var Pingable = func(a netip.Addr) bool {
	return a.Is4() && a.IsGlobalUnicast() && !a.IsPrivate() && !netip.MustParsePrefix("100.64.0.0/10").Contains(a)
}

func serveGame(ctx context.Context, conn net.Conn) {
	var size uint16
	if binary.Read(conn, binary.BigEndian, &size) != nil || size > maxPingRequest {
		return
	}
	raw := make([]byte, size)
	if _, err := io.ReadFull(conn, raw); err != nil {
		return
	}
	out := json.NewEncoder(conn)
	var request exitPingRequest
	err := json.Unmarshal(raw, &request)
	if err == nil {
		err = request.check()
	}
	if err != nil {
		_ = out.Encode(exitPingLine{Error: err.Error()})
		return
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	target, err := gameping.Ping(ctx, request.Addrs, request.Count, time.Duration(request.GapMs)*time.Millisecond, func(t gameping.Trip) {
		if out.Encode(exitPingLine{Trip: &t}) != nil {
			cancel()
		}
	})
	last := exitPingLine{Target: target.String()}
	switch {
	case errors.Is(err, gameping.ErrNoAnswer):
		last = exitPingLine{Silent: true}
	case err != nil:
		last = exitPingLine{Error: err.Error()}
	}
	_ = out.Encode(last)
}

// PingThrough pings a game server the way a client behind the tunnel reaches it: every echo of the exit server
// is added to an echo over the tunnel sent at the same moment.
func PingThrough(ctx context.Context, dial func(ctx context.Context, network, addr string) (net.Conn, error), linkAddr string, addrs []netip.Addr, count int, gap time.Duration, each func(gameping.Trip)) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cfg := Config{Dial: dial, LinkAddr: linkAddr}
	request, err := json.Marshal(exitPingRequest{Addrs: addrs, Count: count, GapMs: int(gap / time.Millisecond)})
	if err != nil {
		return "", err
	}
	way, releaseWay, err := dialLink(ctx, cfg, linkPing)
	if err != nil {
		return "", err
	}
	defer releaseWay()
	// The first echo also pays for the connection a tunnel opens behind this one.
	if _, err := echo(way); err != nil {
		return "", linkErr(ctx, err)
	}
	_ = way.SetDeadline(time.Time{})
	conn, release, err := dialLink(ctx, cfg, linkGame)
	if err != nil {
		return "", err
	}
	defer release()
	head := binary.BigEndian.AppendUint16(nil, uint16(len(request)))
	if _, err := conn.Write(append(head, request...)); err != nil {
		return "", linkErr(ctx, err)
	}
	in := json.NewDecoder(conn)
	var echoes <-chan wayEcho
	for {
		var line exitPingLine
		if err := in.Decode(&line); err != nil {
			if echoes == nil && ctx.Err() == nil && !isTimeout(err) {
				return "", ErrExitTooOld
			}
			return "", linkErr(ctx, err)
		}
		switch {
		case line.Error != "":
			return "", errors.New(line.Error)
		case line.Silent:
			return "", gameping.ErrNoAnswer
		case line.Trip == nil:
			return line.Target, nil
		}
		if echoes == nil {
			echoes = wayEchoes(ctx, cfg, way, gap)
		}
		e, ok := <-echoes
		if !ok {
			return "", ctx.Err()
		}
		took, answered := e.wait(ctx)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		trip := *line.Trip
		if trip.Lost || !answered {
			each(gameping.Trip{Lost: true})
			continue
		}
		trip.WayMs = float64(took.Microseconds()) / 1000
		trip.Ms += trip.WayMs
		each(trip)
	}
}

func isTimeout(err error) bool {
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}
