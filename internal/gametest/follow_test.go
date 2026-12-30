package gametest

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
)

func TestFollowCountsTheTimeAPathWasAwayAsLost(t *testing.T) {
	old := retryEvery
	retryEvery = 50 * time.Millisecond
	t.Cleanup(func() { retryEvery = old })
	const gap = 10 * time.Millisecond
	calls := 0
	ping := func(_ context.Context, _ []netip.Addr, count int, _ time.Duration, each func(gameping.Trip)) (string, error) {
		calls++
		if calls == 2 || calls == 3 {
			return "", errors.New("the tunnel is down")
		}
		for i := range count {
			if calls == 1 && i == 20 {
				return "", errors.New("the tunnel dropped")
			}
			each(gameping.Trip{Ms: 5})
			time.Sleep(gap)
		}
		return "203.0.113.7", nil
	}
	var trips []gameping.Trip
	host, err := Follow(t.Context(), ping, nil, 60, gap, func(tr gameping.Trip) { trips = append(trips, tr) })
	if err != nil || host != "203.0.113.7" || len(trips) != 60 {
		t.Fatalf("Follow = %q, %v with %d echoes, want 60", host, err, len(trips))
	}
	lost := 0
	for i, tr := range trips {
		if tr.Lost {
			lost++
			if i < 20 || i > 50 {
				t.Errorf("echo %d is lost, though the path worked then", i)
			}
		}
	}
	// Three pauses of 50 ms are 15 echoes; a busy machine makes them longer.
	if lost < 13 || lost > 28 {
		t.Errorf("%d echoes lost, want about 15", lost)
	}
}

func TestFollowDoesNotRetryAPathThatNeverWorked(t *testing.T) {
	down := errors.New("no way out")
	calls := 0
	_, err := Follow(t.Context(), func(context.Context, []netip.Addr, int, time.Duration, func(gameping.Trip)) (string, error) {
		calls++
		return "", down
	}, nil, 10, time.Millisecond, func(gameping.Trip) {})
	if !errors.Is(err, down) || calls != 1 {
		t.Errorf("err = %v after %d calls, want the reason at once", err, calls)
	}
}
