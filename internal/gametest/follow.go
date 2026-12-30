package gametest

import (
	"context"
	"net/netip"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
	"github.com/mhsanaei/3x-ui/v3/internal/sitecheck"
)

// retryEvery is the pause before a path that broke is tried again; a variable so a test can shorten it.
var retryEvery = time.Second

// Follow pings to the end of the test. A path that breaks after it worked is tried again, and the time it was
// away counts as lost echoes, since that is what a match would have seen.
func Follow(ctx context.Context, ping sitecheck.PingFunc, addrs []netip.Addr, count int, gap time.Duration, each func(gameping.Trip)) (string, error) {
	done, host, broken := 0, "", false
	var last time.Time
	give := func(t gameping.Trip) {
		if done < count {
			done++
			each(t)
		}
	}
	fill := func() {
		for ; time.Since(last) > gap && done < count; last = last.Add(gap) {
			give(gameping.Trip{Lost: true})
		}
	}
	for {
		found, err := ping(ctx, addrs, count-done, gap, func(t gameping.Trip) {
			if broken {
				fill()
				broken = false
			}
			give(t)
			last = time.Now()
		})
		if found != "" {
			host = found
		}
		if ctx.Err() != nil {
			return host, ctx.Err()
		}
		if err == nil || done >= count {
			return host, nil
		}
		if done == 0 {
			return host, err
		}
		broken = true
		fill()
		select {
		case <-ctx.Done():
			return host, ctx.Err()
		case <-time.After(retryEvery):
		}
	}
}
