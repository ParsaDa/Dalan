package dalan

import (
	"io"
	"path/filepath"
	"testing"
	"time"
)

func TestLearnerFindsTheLimit(t *testing.T) {
	const mb = 1 << 20
	type event struct {
		mb           float64
		opened, seen int // seconds
	}
	tests := []struct {
		name   string
		events []event
		want   float64 // megabytes
	}{
		{"the same size again and again", []event{{5.2, 0, 3}, {5, 0, 3}, {5.6, 3, 6}, {5.1, 3, 6}}, 5},
		{"an outage hits connections of one age", []event{{5, 0, 3}, {5, 0, 3}, {5.1, 0, 3}, {5.1, 0, 3}, {5, 0, 3}, {5, 0, 3}}, 0},
		{"a bad line", []event{{2, 0, 3}, {9, 3, 8}, {30, 8, 15}, {4, 8, 16}, {15, 16, 22}, {70, 16, 40}}, 0},
		{"one odd size among the others", []event{{5, 0, 3}, {40, 0, 3}, {5.1, 3, 6}, {5.2, 3, 6}, {5.3, 6, 9}}, 5},
		{"too small to be worth a connection", []event{{0.1, 0, 1}, {0.1, 1, 2}, {0.1, 2, 3}, {0.1, 3, 4}}, 0},
		{"the filter got stricter", []event{
			{8, 0, 3},
			{8, 0, 3},
			{8, 3, 6},
			{8, 3, 6},
			{3, 6, 9},
			{3, 6, 9},
			{3, 9, 12},
			{3, 9, 12},
		}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var l learner
			start := time.Unix(1000, 0)
			at := func(s int) time.Time { return start.Add(time.Duration(s) * time.Second) }
			for _, e := range tt.events {
				l.trouble(int64(e.mb*mb), at(e.opened), at(e.seen))
			}
			if got := float64(l.limit) / mb; got != tt.want {
				t.Fatalf("limit %.2f MB, want %.2f", got, tt.want)
			}
		})
	}
}

func TestSmartReplacesConnectionsBeforeTheLimit(t *testing.T) {
	const limit = 3 << 20
	e := newEnds(t, 4)
	e.gate.narrow.Store(limit)
	e.entry.Smart, e.exit.Smart = true, true
	e.entry.Status, e.exit.Status = filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	start(t, e.entry)
	start(t, e.exit)
	c := dialUser(t, e.user)
	echoes(t, c, noise(30<<20), nil)
	for _, path := range []string{e.entry.Status, e.exit.Status} {
		st := waitStatus(t, path, func(s *DalanStatus) bool { return s.LimitKB > 0 })
		if st.LimitKB < limit>>10*3/4 || st.LimitKB > limit>>10*3/2 {
			t.Fatalf("learned %d KB on a line that slows each connection after %d", st.LimitKB, limit>>10)
		}
	}
	begin := time.Now()
	echoes(t, c, noise(24<<20), nil)
	if d := time.Since(begin); d > 6*time.Second {
		t.Fatalf("48 MB took %v although the limit is known", d)
	}
}

// The end that sends most does not always choose the probe, so it has to hear of it.
func TestProbeGoesPastTheLimitInBothDirections(t *testing.T) {
	p := newPair(t, func(s *Stream) { _, _ = s.Write(noise(24 << 20)) }, nil)
	p.join(t)
	p.join(t)
	now := time.Now()
	p.entry.mu.Lock()
	p.entry.smart, p.entry.dials, p.entry.learner.limit = true, true, 1<<20
	probe := p.entry.paths[1]
	probe.bytes = 1 << 20
	p.entry.spentShare(probe, now)
	p.entry.mu.Unlock()
	p.exit.mu.Lock()
	p.exit.smart = true
	far := p.exit.paths[1]
	p.exit.mu.Unlock()
	time.Sleep(2*pingEvery + tick)
	s, err := p.entry.Open(0)
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, s) }()
	for range 40 {
		p.exit.mu.Lock()
		sent := far.bytes
		p.exit.mu.Unlock()
		if sent > 2<<20 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("the probe stopped after %d bytes", far.bytes)
}

func TestSmartForgetsALimitThatIsGone(t *testing.T) {
	old := probeEvery
	probeEvery = 2 * time.Second
	t.Cleanup(func() { probeEvery = old })
	e := newEnds(t, 3)
	e.gate.narrow.Store(2 << 20)
	e.exit.Smart, e.entry.Smart = true, true
	e.exit.Status = filepath.Join(t.TempDir(), "b")
	stop := start(t, e.entry)
	stopExit := start(t, e.exit)
	c := dialUser(t, e.user)
	echoes(t, c, noise(20<<20), nil)
	waitStatus(t, e.exit.Status, func(s *DalanStatus) bool { return s.LimitKB > 0 })
	e.gate.narrow.Store(0)
	for range 20 {
		echoes(t, c, noise(8<<20), nil)
		if st, _ := ReadStatus(e.exit.Status); st != nil && st.LimitKB == 0 {
			stopExit()
			stop()
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatal("still changes connections for a limit that is gone")
}
