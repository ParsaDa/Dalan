package dalan

import (
	"path/filepath"
	"testing"
	"time"
)

// bothWays lets the entry of a reverse tunnel dial the exit as well.
func (e *ends) bothWays(t *testing.T) (back *gate) {
	t.Helper()
	e.exit.BackListen, e.exit.Cert, e.exit.Key = freePort(t, "tcp"), e.entry.Cert, e.entry.Key
	back = newGate(t, e.exit.BackListen)
	e.entry.BackDial, e.entry.BackDomain, e.entry.Connections = back.addr, testDomain, e.exit.Connections
	dir := t.TempDir()
	e.entry.Status, e.exit.Status = filepath.Join(dir, "entry"), filepath.Join(dir, "exit")
	return back
}

func uses(way string) func(*DalanStatus) bool {
	return func(s *DalanStatus) bool { return s.Sending == way && s.Receiving == way }
}

func TestUsersGoOverTheOtherDirectionWhenConnectionsFromOutsideFreeze(t *testing.T) {
	e := newEnds(t, 4)
	e.bothWays(t)
	e.gate.after.Store(12 << 10) // enough to connect, then nothing passes
	e.gate.down.Store(true)
	e.gate.up.Store(true)
	start(t, e.entry)
	start(t, e.exit)
	c := dialUser(t, e.user)
	echoes(t, c, noise(4<<20), nil)
	waitStatus(t, e.entry.Status, uses(pathBack))
	before := e.gate.opened()
	time.Sleep(10 * time.Second)
	if n := e.gate.opened() - before; n > 5 {
		t.Errorf("%d more connections were tried in 10s on the way that is blocked", n)
	}
	e.gate.down.Store(false)
	e.gate.up.Store(false)
	waitStatus(t, e.entry.Status, func(s *DalanStatus) bool { return s.Sending == pathHTTPS })
	echoes(t, c, noise(4<<20), nil)
}

func TestATunnelStartsWhenOnlyOneDirectionConnects(t *testing.T) {
	for _, blocked := range []string{"from the exit", "from the entry"} {
		t.Run(blocked, func(t *testing.T) {
			e := newEnds(t, 2)
			e.bothWays(t)
			want := pathHTTPS
			if blocked == "from the exit" {
				e.exit.Dial, want = freePort(t, "tcp"), pathBack
			} else {
				e.entry.BackDial = freePort(t, "tcp")
			}
			start(t, e.entry)
			start(t, e.exit)
			echoes(t, dialUser(t, e.user), noise(1<<20), nil)
			waitStatus(t, e.entry.Status, uses(want))
		})
	}
}

func TestEndsThatDialEachOtherAgreeOnOneSession(t *testing.T) {
	for range 4 {
		e := newEnds(t, 2)
		e.bothWays(t)
		stop := start(t, e.entry)
		start(t, e.exit)
		waitStatus(t, e.entry.Status, uses(pathHTTPS))
		c := dialUser(t, e.user)
		echoes(t, c, noise(1<<20), func() { time.Sleep(time.Second) })
		time.Sleep(500 * time.Millisecond)
		echoes(t, c, noise(1<<20), nil) // no later connection may replace the session under a user
		stop()
		again := e.entry
		again.Forwards = append([]Forward(nil), again.Forwards...)
		again.Forwards[0].Listen = freePort(t, "tcp")
		start(t, again)
		echoes(t, dialUser(t, again.Forwards[0].Listen), noise(1<<20), nil)
	}
}

func TestTheOtherDirectionLearnsTheAddressOfTheExit(t *testing.T) {
	e := newEnds(t, 2)
	e.bothWays(t)
	e.entry.BackDial = e.exit.BackListen[len("127.0.0.1"):] // a port alone
	e.entry.BackDomain = ""
	start(t, e.entry)
	start(t, e.exit)
	waitStatus(t, e.entry.Status, uses(pathHTTPS))
	waitStatus(t, e.entry.Status, func(s *DalanStatus) bool {
		for _, w := range s.Ways {
			if w.Way == pathBack && w.State == WayReady {
				return true
			}
		}
		return false
	})
}

func TestPingFromTheEntryReplacesPingFromTheExit(t *testing.T) {
	needPing(t)
	e := newEnds(t, 2)
	e.bothWays(t)
	e.exit.Dial = "127.0.0.9:9"                                        // pings to an address nobody answers at
	e.exit.BackListen, e.entry.BackDial = "127.0.0.2:9", "127.0.0.2:9" // apart from the address the entry hears
	for _, c := range []*Config{&e.entry, &e.exit} {
		c.Paths, c.PingMbit = []string{pathPing}, 100
	}
	start(t, e.entry)
	start(t, e.exit)
	echoes(t, dialUser(t, e.user), noise(1<<20), nil)
	waitStatus(t, e.entry.Status, uses(pathPingBack))
}
