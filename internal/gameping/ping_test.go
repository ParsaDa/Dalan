package gameping

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"
)

func openPing(t *testing.T) {
	t.Helper()
	p, err := listen()
	if err != nil {
		t.Skipf("this machine allows no ping: %v", err)
	}
	p.close()
}

func addrs(list ...string) []netip.Addr {
	out := make([]netip.Addr, len(list))
	for i, a := range list {
		out[i] = netip.MustParseAddr(a)
	}
	return out
}

// A broadcast address needs a permission no ping asks for, so nothing there answers.
func TestPingTakesTheFirstAddressThatAnswers(t *testing.T) {
	openPing(t)
	var trips []Trip
	target, err := Ping(t.Context(), addrs("255.255.255.255", "127.0.0.2", "127.0.0.1"), 5, 10*time.Millisecond, func(tr Trip) { trips = append(trips, tr) })
	if err != nil {
		t.Fatal(err)
	}
	if target.String() != "127.0.0.2" {
		t.Errorf("target = %s, want the first that answers, 127.0.0.2", target)
	}
	if len(trips) != 5 {
		t.Fatalf("%d trips, want 5", len(trips))
	}
	for _, tr := range trips {
		if tr.Lost || tr.Ms <= 0 || tr.Ms > 100 {
			t.Errorf("trip = %+v, want an answer from this machine", tr)
		}
	}
}

func TestPingSaysWhenNoAddressAnswers(t *testing.T) {
	openPing(t)
	_, err := Ping(t.Context(), addrs("255.255.255.255"), 3, 10*time.Millisecond, func(Trip) { t.Error("a trip was reported") })
	if !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("err = %v, want ErrNoAnswer", err)
	}
}

func TestTwoPingsAtOnceDoNotTakeEachOthersAnswers(t *testing.T) {
	openPing(t)
	done := make(chan int, 2)
	for range 2 {
		go func() {
			answered := 0
			_, _ = Ping(context.Background(), addrs("127.0.0.1"), 20, 5*time.Millisecond, func(tr Trip) {
				if !tr.Lost {
					answered++
				}
			})
			done <- answered
		}()
	}
	for range 2 {
		if n := <-done; n != 20 {
			t.Errorf("%d of 20 answered", n)
		}
	}
}

// The way over a tunnel is measured by a clock of its own, so a pace that falls behind pairs the wrong echoes.
func TestPingKeepsItsPace(t *testing.T) {
	openPing(t)
	const count, gap = 400, 2 * time.Millisecond
	start := time.Now()
	if _, err := Ping(t.Context(), addrs("127.0.0.1"), count, gap, func(Trip) {}); err != nil {
		t.Fatal(err)
	}
	if took, want := time.Since(start), (count-1)*gap; took < want || took > want+40*time.Millisecond {
		t.Errorf("%d echoes took %v, want %v", count, took, want)
	}
}
