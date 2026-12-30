package sitecheck

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
)

// PingFunc pings the first of the addresses that answers, over the path under test, and says which one it was.
type PingFunc func(ctx context.Context, addrs []netip.Addr, count int, gap time.Duration, each func(gameping.Trip)) (string, error)

// Path is the way to the services: Dial opens a connection over it, Ping reaches what answers only a ping.
type Path struct {
	Dial DialFunc
	Ping PingFunc
}

// PingHere pings from this server's own internet.
func PingHere(ctx context.Context, addrs []netip.Addr, count int, gap time.Duration, each func(gameping.Trip)) (string, error) {
	target, err := gameping.Ping(ctx, addrs, count, gap, each)
	if !target.IsValid() {
		return "", err
	}
	return target.String(), err
}

// Through is the path of a tunnel whose exit end answers speed tests at linkAddr.
func Through(dial DialFunc, linkAddr string) Path {
	return Path{Dial: dial, Ping: func(ctx context.Context, addrs []netip.Addr, count int, gap time.Duration, each func(gameping.Trip)) (string, error) {
		return speedtest.PingThrough(ctx, dial, linkAddr, addrs, count, gap, each)
	}}
}

func addrs(list ...string) []netip.Addr {
	out := make([]netip.Addr, len(list))
	for i, a := range list {
		out[i] = netip.MustParseAddr(a)
	}
	return out
}

// pingOnly measures a server that answers nothing but a ping. Silence proves nothing about the game, so it is unknown.
func pingOnly(ctx context.Context, path Path, site Site) SiteResult {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout+gameping.AnswerWait)
	defer cancel()
	var trips []time.Duration
	host, err := path.Ping(ctx, site.pings, pingSamplesGame, pingGap, func(t gameping.Trip) {
		if !t.Lost {
			trips = append(trips, time.Duration(t.Ms*float64(time.Millisecond)))
		}
	})
	r := SiteResult{Id: site.Id, Status: StatusUnknown}
	switch {
	case len(trips) > 0:
		r.Status, r.PingMs, r.JitterMs = StatusOpen, middle(trips), spread(trips)
		if err == nil {
			r.Host, r.PingHost = host, host
		}
	case err == nil, errors.Is(err, gameping.ErrNoAnswer):
		r.Reason = ReasonNoPing
	case errors.Is(err, speedtest.ErrExitTooOld):
		r.Reason = ReasonExitOld
	default:
		r.Reason, r.Detail = ReasonOther, err.Error()
	}
	return r
}
