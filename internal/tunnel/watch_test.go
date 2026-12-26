package tunnel

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWatchAnnouncesOnlyTheSecondMissAndTheReturn(t *testing.T) {
	w := NewWatch()
	at := time.Unix(1000, 0)
	step := func(ok bool) (RealCheck, Change) {
		at = at.Add(30 * time.Second)
		return w.Record(7, RealCheck{OK: ok}, at)
	}
	for i, tc := range []struct {
		ok     bool
		change Change
		down   bool
		since  int64
	}{
		{true, Unchanged, false, 0},
		{false, Unchanged, false, 0},
		{true, Unchanged, false, 0},
		{false, Unchanged, false, 0},
		{false, WentDown, true, 1120},
		{false, Unchanged, true, 1120},
		{true, CameBack, false, 0},
		{true, Unchanged, false, 0},
	} {
		got, change := step(tc.ok)
		if change != tc.change || got.Down != tc.down || got.DownSince != tc.since {
			t.Errorf("step %d: change %v down %v since %d, want %v %v %d", i, change, got.Down, got.DownSince, tc.change, tc.down, tc.since)
		}
	}
}

func TestWatchStaysQuietForATunnelThatNeverWorked(t *testing.T) {
	w := NewWatch()
	now := time.Unix(1000, 0)
	w.Record(1, RealCheck{}, now)
	got, change := w.Record(1, RealCheck{}, now.Add(time.Minute))
	if !got.Down || change != Unchanged {
		t.Fatalf("down %v change %v, want a down tunnel without a notice", got.Down, change)
	}
	if _, change := w.Record(1, RealCheck{OK: true}, now.Add(2*time.Minute)); change != Unchanged {
		t.Fatalf("the first success was announced as %v", change)
	}
}

func TestWatchForgetsATunnelThatWasSwitchedOff(t *testing.T) {
	w := NewWatch()
	w.Record(1, RealCheck{}, time.Unix(1, 0))
	w.Record(2, RealCheck{OK: true}, time.Unix(1, 0))
	w.Keep(map[int]bool{2: true})
	if w.Get(1) != nil || w.Get(2) == nil {
		t.Fatalf("kept %v and %v, want only tunnel 2", w.Get(1), w.Get(2))
	}
}

func TestCheckRealTellsADeadTunnelFromAnExitWithoutInternet(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/trace" {
			_, _ = w.Write([]byte("ip=203.0.113.77\nloc=DE\n"))
		}
	}))
	defer site.Close()
	blocked := site.URL + "/blocked"
	direct := func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	broken := func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("no path") }
	yes, no := func() bool { return true }, func() bool { return false }

	got := CheckReal(direct, no, []string{"http://127.0.0.1:1/", site.URL + "/trace"}, time.Second)
	if !got.OK || got.ExitIP != "203.0.113.77" || got.ExitLoc != "DE" {
		t.Errorf("second address: %+v, want OK from 203.0.113.77 DE", got)
	}
	if got := CheckReal(broken, yes, []string{blocked}, time.Second); got.OK || got.Reason != RealNoInternet {
		t.Errorf("answering exit: %+v, want %s", got, RealNoInternet)
	}
	if got := CheckReal(broken, no, []string{blocked}, time.Second); got.OK || got.Reason != RealNoAnswer {
		t.Errorf("silent exit: %+v, want %s", got, RealNoAnswer)
	}
}
