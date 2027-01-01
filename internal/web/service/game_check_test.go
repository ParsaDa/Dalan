package service

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
	"github.com/mhsanaei/3x-ui/v3/internal/gametest"
	"github.com/mhsanaei/3x-ui/v3/internal/sitecheck"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
)

func needPing(t *testing.T) {
	t.Helper()
	if _, err := gameping.Ping(t.Context(), []netip.Addr{netip.MustParseAddr("127.0.0.1")}, 1, time.Millisecond, func(gameping.Trip) {}); err != nil {
		t.Skipf("this machine allows no ping: %v", err)
	}
}

func TestANodeIsAskedForTheTestInShortStretchesOfOneAddress(t *testing.T) {
	var asked []runtime.GamePingRequest
	call := func(_ context.Context, r runtime.GamePingRequest) (runtime.GamePingAnswer, error) {
		asked = append(asked, r)
		return runtime.GamePingAnswer{Target: "203.0.113.8", Trips: make([]gameping.Trip, r.Count)}, nil
	}
	got := 0
	both := []netip.Addr{netip.MustParseAddr("203.0.113.7"), netip.MustParseAddr("203.0.113.8")}
	target, err := pingFromNode(call)(t.Context(), both, 2*gameNodeChunk+50, gametest.Gap, func(gameping.Trip) { got++ })
	if err != nil || target != "203.0.113.8" || got != 2*gameNodeChunk+50 {
		t.Fatalf("target %q, %d echoes (%v)", target, got, err)
	}
	if len(asked) != 3 || asked[2].Count != 50 || len(asked[0].Addrs) != 2 || len(asked[1].Addrs) != 1 || asked[1].Addrs[0] != both[1] {
		t.Errorf("asked %+v, want three stretches, all but the first at the address that answered", asked)
	}
	silent := func(context.Context, runtime.GamePingRequest) (runtime.GamePingAnswer, error) {
		return runtime.GamePingAnswer{}, nil
	}
	if _, err := pingFromNode(silent)(t.Context(), both, 5, gametest.Gap, func(gameping.Trip) {}); !errors.Is(err, gameping.ErrNoAnswer) {
		t.Errorf("a silent address gave %v", err)
	}
}

func TestPlacesStartWithTheNearestAndNameWhyNoneIsReached(t *testing.T) {
	var targets []sitecheck.Site
	for _, address := range []string{"203.0.113.1", "203.0.113.2", "203.0.113.3"} {
		site, err := sitecheck.Custom(address)
		if err != nil {
			t.Fatal(err)
		}
		targets = append(targets, site)
	}
	ms := map[string]float64{"203.0.113.1": 90, "203.0.113.3": 40}
	ping := func(_ context.Context, addrs []netip.Addr, _ int, _ time.Duration, each func(gameping.Trip)) (string, error) {
		if ms[addrs[0].String()] == 0 {
			return "", gameping.ErrNoAnswer
		}
		each(gameping.Trip{Ms: ms[addrs[0].String()]})
		return addrs[0].String(), nil
	}
	places, err := gamePlaces(t.Context(), ping, targets, 2)
	if err != nil || len(places) != 2 || places[0] != (GamePlace{"custom:203.0.113.3", "203.0.113.3", 40}) || places[1].PingMs != 90 {
		t.Errorf("places = %+v (%v)", places, err)
	}
	down := errors.New("the tunnel is down")
	_, err = gamePlaces(t.Context(), func(context.Context, []netip.Addr, int, time.Duration, func(gameping.Trip)) (string, error) {
		return "", down
	}, targets, 2)
	if !errors.Is(err, down) {
		t.Errorf("err = %v, want the reason of the path", err)
	}
}

func TestAStoppedGameTestKeepsWhatItMeasured(t *testing.T) {
	needPing(t)
	newTunnelDB(t)
	svc := &SiteCheckService{}
	if err := svc.SetCustom([]string{"127.0.0.9"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.StartGame(nil, "custom:gone"); err == nil {
		t.Error("a match server that is not in the list was accepted")
	}
	if err := svc.StartGame([]string{SitePathDirect}, "custom:127.0.0.9"); err != nil {
		t.Fatal(err)
	}
	if err := svc.StartGame(nil, ""); !errors.Is(err, ErrGameTestRunning) {
		t.Errorf("a second test: %v", err)
	}
	wait := func(what string, ok func(GameTestState) bool) GameTestState {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			state, err := svc.GameState()
			if err != nil {
				t.Fatal(err)
			}
			if ok(state) {
				return state
			}
			if time.Now().After(end) {
				t.Fatalf("no %s: %+v", what, state)
			}
		}
	}
	wait("echoes", func(s GameTestState) bool { return s.Columns[0].Echoes >= 5 })
	svc.StopGame()
	wait("end", func(s GameTestState) bool { return !s.Running })
	// A panel that starts again reads the test from its settings.
	gameTests.mu.Lock()
	gameTests.loaded, gameTests.last = false, gameRun{}
	gameTests.mu.Unlock()
	state := wait("kept test", func(s GameTestState) bool { return len(s.Columns) == 1 })
	c := state.Columns[0]
	// The ping is not checked: a loopback echo can take less than the 0.1 ms it is rounded to.
	if c.Echoes < 5 || c.LossPercent != 0 || c.Host != "127.0.0.9" || c.Target != "custom:127.0.0.9" || c.Error != "" || state.FinishedAt == 0 {
		t.Errorf("kept %+v", c)
	}
}
