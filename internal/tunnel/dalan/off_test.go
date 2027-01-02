package dalan

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func (e *ends) off(ways ...string) { e.entry.Off, e.exit.Off = ways, ways }

func (e *ends) reports(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	e.entry.Status, e.exit.Status = filepath.Join(dir, "entry"), filepath.Join(dir, "exit")
}

func TestHTTPSThatIsOffIsNeverDialledWhileTheCDNCarriesUsers(t *testing.T) {
	e := newEnds(t, 2)
	e.withUDP(t)
	e.reports(t)
	middle := newCDN(t, e.entry.Listen)
	e.entry.CDN, e.exit.CDN = middle.addr, middle.addr
	e.off(pathHTTPS, pathUDP)
	start(t, e.entry)
	start(t, e.exit)
	echoes(t, dialUser(t, e.user), noise(4<<20), nil)
	waitStatus(t, e.entry.Status, uses(pathCDN))
	for _, got := range tested(t, e.entry.Status, e.entry.Status, e.exit.Status) {
		if len(got) != 1 || got[pathCDN].State != TestWorks {
			t.Errorf("tested %v, want the CDN alone", got)
		}
	}
	if n := e.gate.opened(); n != 0 {
		t.Errorf("%d connections were made over the way that is off", n)
	}
}

func TestAnEndWhoseHTTPSIsOffLetsNobodyInThere(t *testing.T) {
	e := newEnds(t, 1)
	middle := newCDN(t, e.entry.Listen)
	e.entry.CDN, e.entry.Off = middle.addr, []string{pathHTTPS}
	start(t, e.entry)
	e.exit.CDN = middle.addr
	e.exit.Off = e.entry.Off
	start(t, e.exit)
	echoes(t, dialUser(t, e.user), []byte("up"), nil)
	c, err := dialHTTPS(t.Context(), e.entry.Listen, testDomain, testSecret, hello{Session: [16]byte{1}, Path: 1, First: true})
	if err == nil {
		_ = c.Close()
		t.Fatal("the other end came in over the way that is off")
	}
}

func TestOnlyTheServerThatListensConnects(t *testing.T) {
	e := newEnds(t, 2)
	e.withUDP(t)
	back := e.bothWays(t)
	e.off(pathHTTPS, pathUDP)
	stop := start(t, e.entry)
	start(t, e.exit)
	c := dialUser(t, e.user)
	echoes(t, c, noise(1<<20), nil)
	waitStatus(t, e.entry.Status, uses(pathBack))
	time.Sleep(time.Second)
	echoes(t, c, noise(1<<20), nil) // the end that dials nothing must not end the session
	if back.opened() == 0 || e.gate.opened() != 0 {
		t.Errorf("%d connections from the entry and %d from the exit", back.opened(), e.gate.opened())
	}
	stop()
	again := e.entry
	again.Forwards = slices.Clone(again.Forwards)
	again.Forwards[0].Listen = freePort(t, "tcp")
	start(t, again)
	echoes(t, dialUser(t, again.Forwards[0].Listen), noise(1<<20), nil)
}

func TestTheAddressOfTheExitIsLearnedWithoutHTTPS(t *testing.T) {
	e := newEnds(t, 2)
	e.withUDP(t)
	e.bothWays(t)
	e.entry.BackDial, e.entry.BackDomain = e.exit.BackListen[len("127.0.0.1"):], ""
	e.off(pathHTTPS)
	start(t, e.entry)
	start(t, e.exit)
	waitStatus(t, e.entry.Status, uses(pathBack))
}

func TestPingOffInOneDirection(t *testing.T) {
	needPing(t)
	for off, want := range map[string]string{pathPing: pathPingBack, pathPingBack: pathPing} {
		t.Run(off, func(t *testing.T) {
			e := newEnds(t, 1)
			e.withPing()
			e.bothWays(t)
			e.exit.Dial, e.exit.BackListen, e.entry.BackDial = "127.0.0.1:9", "127.0.0.2:9", "127.0.0.2:9"
			e.off(pathHTTPS, pathBack, off)
			start(t, e.entry)
			start(t, e.exit)
			echoes(t, dialUser(t, e.user), noise(1<<20), nil)
			st := waitStatus(t, e.entry.Status, uses(want))
			if len(st.Ways) != 1 {
				t.Errorf("ways %+v, want %s alone", st.Ways, want)
			}
		})
	}
}

func TestATunnelNeedsAWayThatIsOn(t *testing.T) {
	e := newEnds(t, 1)
	for _, tc := range []struct {
		off  []string
		back string
		want string
	}{
		{[]string{pathHTTPS}, "", "every way is off"},
		{[]string{"carrier pigeon"}, "", "unknown way"},
		{[]string{pathHTTPS}, ":2083", "address of the other server"},
		{[]string{pathHTTPS}, "192.0.2.1:2083", ""},
	} {
		c := e.entry
		c.Off, c.BackDial = tc.off, tc.back
		err := c.Validate()
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("off %v with %q gave %v, want %q", tc.off, tc.back, err, tc.want)
		}
	}
}
