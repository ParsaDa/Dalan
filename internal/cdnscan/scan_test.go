package cdnscan

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func ranges(t *testing.T, lines ...string) []netip.Prefix {
	t.Helper()
	out, err := ParseRanges(lines)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRangesAreReadOnceAndOnlyFromTheInternet(t *testing.T) {
	got := ranges(t, " 185.143.233.9/24 ", "", "185.143.232.0/22", "8.8.8.8", "185.143.235.1")
	if len(got) != 2 || got[0].String() != "8.8.8.8/32" || got[1].String() != "185.143.232.0/22" || Count(got) != 1025 {
		t.Fatalf("read %v with %d addresses", got, Count(got))
	}
	for line, want := range map[string]string{
		"10.0.0.0/24": "not a range of a CDN", "127.0.0.1": "not a range of a CDN", "100.64.1.0/24": "not a range of a CDN",
		"1.0.0.0/7": "not a range of a CDN", "2001:db8::/32": "not an IPv4", "cdn.example.com": "not an IPv4", "": "no range",
	} {
		if _, err := ParseRanges([]string{line}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q gave %v, want %q", line, err, want)
		}
	}
}

func TestTheBuiltInRangesCanBeScanned(t *testing.T) {
	for id, want := range map[string]int{"arvan": 2300, "cloudflare": 5955} {
		p, _ := ProviderByID(id)
		first, whole := firstRound(ranges(t, p.builtIn...))
		if whole != (id == "arvan") || len(first) < want-50 || len(first) > want+50 {
			t.Errorf("%s starts with %d addresses, all of them: %v", id, len(first), whole)
		}
	}
}

// network plays the servers of a CDN and counts how often each was asked.
type network struct {
	mu    sync.Mutex
	asked map[netip.Addr]int
	does  func(a netip.Addr, time int) CDNCheck
}

func (n *network) check(_ context.Context, addrs []netip.Addr, load bool) ([]CDNCheck, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []CDNCheck
	for _, a := range addrs {
		n.asked[a]++
		c := n.does(a, n.asked[a])
		c.Address, c.Loaded = a.String(), load && c.State == Works
		out = append(out, c)
	}
	return out, nil
}

func TestAShortListIsAskedWholeAndTheBestComeFirst(t *testing.T) {
	frozen := netip.MustParseAddr("185.143.235.5")
	flaky, slow, fast := netip.MustParseAddr("185.143.232.5"), netip.MustParseAddr("185.143.232.200"), netip.MustParseAddr("185.143.233.77")
	n := &network{asked: map[netip.Addr]int{}, does: func(a netip.Addr, time int) CDNCheck {
		switch {
		case a == frozen && time > 1:
			return CDNCheck{State: Answers, Error: "stops carrying data"}
		case a == frozen, a == flaky && time < 3:
			return CDNCheck{State: Works, LatencyMs: 10}
		case a == slow:
			return CDNCheck{State: Works, LatencyMs: 900}
		case a == fast:
			return CDNCheck{State: Works, LatencyMs: 200}
		case a.As4()[2] == 234:
			return CDNCheck{State: Answers, Error: "cut behind it"}
		}
		return CDNCheck{State: Silent}
	}}
	s := New(ranges(t, "185.143.232.0/22"), n.check)
	if err := s.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	p := s.Progress()
	if p.Step != StepDone || p.Works != 3 || p.Answers != 257 || p.Silent != 1024-260 || p.Example != "stops carrying data" || p.Light {
		t.Fatalf("found %+v", p)
	}
	if !p.Whole || p.ToClose != 0 || p.Done != 1024 || p.Percent != 100 || p.Retested != 7 || p.Passed != 3 {
		t.Errorf("counted %+v", p)
	}
	for cell, want := range map[string]int{"0": 0, "1": 1024 - 260, "2": 256, "3": 2, "4": 2} {
		if got := strings.Count(p.Cells, cell); got != want {
			t.Errorf("%d dots show %s, want %d", got, cell, want)
		}
	}
	var order []string
	for _, b := range p.Best {
		order = append(order, b.Address)
	}
	if strings.Join(order, " ") != fast.String()+" "+slow.String()+" "+flaky.String() {
		t.Errorf("the best are %v", p.Best)
	}
	if b := p.Best[2]; b.Passed != 2 || b.Asked != 3 {
		t.Errorf("the one that stopped passed %d of %d", b.Passed, b.Asked)
	}
	if len(p.Ranges) != 2 || p.Ranges[0] != (CDNRange{Range: "185.143.232.0/24", Works: 2, Asked: 256}) {
		t.Errorf("ranges %v", p.Ranges)
	}
}

func TestALongListIsSampledAndLookedIntoWhereItWorks(t *testing.T) {
	works := netip.MustParsePrefix("104.16.7.0/24")
	n := &network{asked: map[netip.Addr]int{}, does: func(a netip.Addr, _ int) CDNCheck {
		if works.Contains(a) {
			return CDNCheck{State: Works, LatencyMs: 50}
		}
		return CDNCheck{State: Silent}
	}}
	s := New(ranges(t, "104.16.0.0/16"), n.check)
	if err := s.Run(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(n.asked) != 256+deepEach {
		t.Errorf("%d addresses were asked, want one of each block and %d more", len(n.asked), deepEach)
	}
	p := s.Progress()
	if p.Whole || p.ToClose != deepEach || p.Closer != deepEach || p.Done != 256+deepEach || p.Total != p.Done {
		t.Errorf("counted %+v", p)
	}
	// 13 are found, each tried twice more with data; the map has a dot for each block.
	if p.Retested != 26 || p.Passed != 13 || len(p.Cells) != 256 || strings.Count(p.Cells, "4") != 1 || strings.Count(p.Cells, "1") != 255 {
		t.Errorf("tried %d again, %d passed, map %s", p.Retested, p.Passed, p.Cells)
	}
	if len(p.Best) != 1+deepEach || len(p.Ranges) != 1 || p.Ranges[0].Range != works.String() {
		t.Errorf("found %v in %v", p.Best, p.Ranges)
	}
}

func TestAScanThatIsStoppedKeepsWhatItFound(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	n := &network{asked: map[netip.Addr]int{}, does: func(netip.Addr, int) CDNCheck {
		cancel()
		return CDNCheck{State: Works, LatencyMs: 50}
	}}
	s := New(ranges(t, "185.143.232.0/22"), n.check)
	if err := s.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if p := s.Progress(); len(p.Best) == 0 || p.Done > 2*workers*BatchSize {
		t.Fatalf("kept %d after %d", len(p.Best), p.Done)
	}

	gone := errors.New("the node does not answer")
	s = New(ranges(t, "185.143.232.0/22"), func(context.Context, []netip.Addr, bool) ([]CDNCheck, error) { return nil, gone })
	if err := s.Run(t.Context()); !errors.Is(err, gone) {
		t.Fatalf("a checker that failed gave %v", err)
	}
}

func TestAScanCanBeHeldAndEndedEarly(t *testing.T) {
	var s *Scan
	var hold sync.Once
	n := &network{asked: map[netip.Addr]int{}, does: func(netip.Addr, int) CDNCheck {
		hold.Do(func() { s.Pause(true) })
		return CDNCheck{State: Works, LatencyMs: 50}
	}}
	s = New(ranges(t, "185.143.232.0/22"), n.check)
	over := make(chan error, 1)
	go func() { over <- s.Run(t.Context()) }()
	// What was on its way still counts, and nothing more starts.
	time.Sleep(3 * holdCheck)
	held := s.Progress()
	if most := 2 * workers * BatchSize; held.Done == 0 || held.Done > most {
		t.Fatalf("%d were asked while the scan was held, want at most %d", held.Done, most)
	}
	if held.Percent <= 0 || held.Percent >= 50 || held.SecondsLeft <= 0 || held.Rate <= 0 {
		t.Errorf("held at %+v", held)
	}
	if again := s.Progress(); again.SecondsLeft != held.SecondsLeft {
		t.Errorf("the time left went from %d to %d while held", held.SecondsLeft, again.SecondsLeft)
	}
	s.Finish()
	if err := <-over; err != nil {
		t.Fatal(err)
	}
	p := s.Progress()
	if p.Step != StepDone || p.Percent != 100 || p.Done != held.Done || p.Passed == 0 || p.Best[0].Passed != 3 {
		t.Errorf("ended with %+v", p)
	}
}
