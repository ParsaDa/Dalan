package sitecheck

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
)

func TestAMatchServerIsMeasuredByPingAndNeverCalledClosed(t *testing.T) {
	site, err := Custom("162.62.62.152")
	if err != nil {
		t.Fatal(err)
	}
	answering := func(err error, trips ...gameping.Trip) PingFunc {
		return func(_ context.Context, addrs []netip.Addr, _ int, _ time.Duration, each func(gameping.Trip)) (string, error) {
			for _, trip := range trips {
				each(trip)
			}
			return addrs[0].String(), err
		}
	}
	for name, tc := range map[string]struct {
		ping PingFunc
		want SiteResult
	}{
		"answers": {
			answering(nil, gameping.Trip{Ms: 50}, gameping.Trip{Lost: true}, gameping.Trip{Ms: 60}, gameping.Trip{Ms: 52}),
			SiteResult{Status: StatusOpen, PingMs: 52, JitterMs: 9, Host: "162.62.62.152", PingHost: "162.62.62.152"},
		},
		"every echo lost": {answering(nil, gameping.Trip{Lost: true}), SiteResult{Status: StatusUnknown, Reason: ReasonNoPing}},
		"silent":          {answering(gameping.ErrNoAnswer), SiteResult{Status: StatusUnknown, Reason: ReasonNoPing}},
		"old exit server": {answering(speedtest.ErrExitTooOld), SiteResult{Status: StatusUnknown, Reason: ReasonExitOld}},
		"tunnel down":     {answering(errors.New("no way out")), SiteResult{Status: StatusUnknown, Reason: ReasonOther, Detail: "no way out"}},
	} {
		t.Run(name, func(t *testing.T) {
			tc.want.Id = "custom:162.62.62.152"
			if got := check(t.Context(), Path{Ping: tc.ping}, site); got != tc.want {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

// The exit server refuses anything else, and one bad address would hide the whole region.
func TestEveryMatchServerCanBePingedThroughATunnel(t *testing.T) {
	for _, site := range Catalog {
		if (site.Category == CategoryMatches) != site.PingOnly || site.PingOnly != (len(site.pings) > 0) {
			t.Errorf("%s: category %s, ping only %v, %d addresses", site.Id, site.Category, site.PingOnly, len(site.pings))
		}
		for _, a := range site.pings {
			if !speedtest.Pingable(a) {
				t.Errorf("%s: %s is not public", site.Id, a)
			}
		}
	}
}
