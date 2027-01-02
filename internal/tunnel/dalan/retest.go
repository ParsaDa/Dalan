package dalan

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"slices"
	"sync"
	"time"
)

const (
	askedEvery = 500 * time.Millisecond
	askWait    = 5 * time.Second
	// probeTests is how many packets of testSize a way has to carry in each direction, about 300 KB: a filter
	// that freezes connections lets the first few KB pass.
	probeTests = 256
	probeWait  = 15 * time.Second
	// testWait ends a test whose other end went silent.
	testWait = 40 * time.Second
	// probePaths is where the numbers of the connections that only test begin.
	probePaths = 1 << 30
)

// States of a way in a test.
const (
	TestRunning = "testing"
	TestWorks   = "works"  // carried enough data in both directions
	TestStops   = "stops"  // connects, but stops carrying data
	TestClosed  = "closed" // does not connect
	TestSilent  = "silent" // the other server, which opens this way, never said how it went
)

// Problems that keep a test from starting.
const (
	TestTunnelDown = "down"
	TestOldPeer    = "oldPeer"
)

// DalanWayTest is how one way did when it was tested.
type DalanWayTest struct {
	Way       string `json:"way" example:"cdn"`
	State     string `json:"state" example:"works"`
	LatencyMs int64  `json:"latencyMs" example:"82"`
	// KB is how much passed in the weaker direction.
	KB    int64  `json:"kb" example:"300"`
	Error string `json:"error" example:""`
}

// DalanTest is a test of every way of a tunnel, made while users stay on the way they have.
type DalanTest struct {
	At      int64  `json:"at" example:"1766966400"`
	Running bool   `json:"running" example:"false"`
	Problem string `json:"problem" example:""`
	// Ways holds the ways that are set up; the others were not tested.
	Ways []DalanWayTest `json:"ways"`
}

// testMessage tells the other end how the ways did that this end opens. A number it does not know starts the test there.
type testMessage struct {
	ID   uint32         `json:"id"`
	Ways []DalanWayTest `json:"ways"`
}

type tests struct {
	mu sync.Mutex
	// id names the test at both ends; merged is the number of one that became part of it.
	id, merged uint32
	last       *DalanTest
}

// now gives a copy of the last test.
func (t *tests) now() *DalanTest {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last == nil {
		return nil
	}
	c := *t.last
	c.Ways = slices.Clone(c.Ways)
	return &c
}

// put needs t.mu.
func (t *tests) put(r DalanWayTest) {
	i := slices.IndexFunc(t.last.Ways, func(w DalanWayTest) bool { return w.Way == r.Way })
	if i < 0 {
		t.last.Ways = append(t.last.Ways, r)
	} else {
		t.last.Ways[i] = r
	}
	t.last.Running = slices.ContainsFunc(t.last.Ways, func(w DalanWayTest) bool { return w.State == TestRunning })
}

func askFile(status string) string { return status + ".ask" }

// AskTest has the running tunnel that writes the status file at path test all its ways. It returns once the test
// began; how it goes on appears in that file.
func AskTest(path string) (*DalanTest, error) {
	if _, err := ReadStatus(path); err != nil {
		return nil, err
	}
	asked := time.Now().Unix()
	if err := os.WriteFile(askFile(path), nil, 0o600); err != nil {
		return nil, err
	}
	defer os.Remove(askFile(path))
	for end := time.Now().Add(askWait); time.Now().Before(end); time.Sleep(askedEvery / 5) {
		st, err := ReadStatus(path)
		if err == nil && st.Test != nil && (st.Test.Running || st.Test.At >= asked) {
			return st.Test, nil
		}
	}
	return nil, errNotTesting
}

func (t *tunnel) startTest() {
	problem := TestTunnelDown
	s := t.session(0)
	if s != nil {
		s.mu.Lock()
		if s.level < ranks && s.peerLevel < ranks {
			problem = ""
			if !s.peerTests {
				problem = TestOldPeer
			}
		}
		s.mu.Unlock()
	}
	if problem == "" {
		t.test(s, rand.Uint32())
		return
	}
	t.tests.mu.Lock()
	defer t.tests.mu.Unlock()
	if t.tests.last == nil || !t.tests.last.Running {
		t.tests.last = &DalanTest{At: time.Now().Unix(), Problem: problem, Ways: []DalanWayTest{}}
	}
}

// opens says whether this end opens the connections of a way.
func (t *tunnel) opens(way string) bool {
	return (way == pathBack || way == pathPingBack) == (t.cfg.Dial == "")
}

// test starts a test under a number unless one runs, and tells the other end to do its part.
func (t *tunnel) test(s *Session, id uint32) {
	t.tests.mu.Lock()
	if t.tests.last != nil && t.tests.last.Running {
		t.tests.mu.Unlock()
		return
	}
	now := &DalanTest{At: time.Now().Unix(), Ways: []DalanWayTest{}}
	t.tests.id, t.tests.last = id, now
	var mine []int
	for rank, way := range wayNames {
		if !t.cfg.uses(way) {
			continue
		}
		t.tests.put(DalanWayTest{Way: way, State: TestRunning})
		if t.opens(way) {
			mine = append(mine, rank)
		}
	}
	t.tests.mu.Unlock()
	t.say("testing every way")
	t.tell(s)
	for _, rank := range mine {
		go func() {
			r := t.probe(s, rank)
			s.judge(rank, r.State)
			t.tests.mu.Lock()
			if t.tests.last == now {
				t.tests.put(r)
			}
			t.tests.mu.Unlock()
			t.say("test of " + r.Way + ": " + r.State + " " + r.Error)
			t.tell(s)
		}()
	}
	time.AfterFunc(testWait, func() {
		t.tests.mu.Lock()
		defer t.tests.mu.Unlock()
		if t.tests.last != now {
			return
		}
		for _, w := range slices.Clone(now.Ways) {
			if w.State == TestRunning {
				w.State = TestSilent
				t.tests.put(w)
			}
		}
	})
}

// tell sends the other end what this one knows of the ways it opens.
func (t *tunnel) tell(s *Session) {
	t.tests.mu.Lock()
	m := testMessage{ID: t.tests.id, Ways: slices.DeleteFunc(slices.Clone(t.tests.last.Ways), func(w DalanWayTest) bool { return !t.opens(w.Way) })}
	t.tests.mu.Unlock()
	b, _ := json.Marshal(m)
	s.mu.Lock()
	s.control = append(s.control, &frame{buf: seal(append(record(recTest, len(b)), b...))})
	s.mu.Unlock()
	s.wake.Broadcast()
}

// testSaid takes what the other end says of its ways. Both may have asked at once: then the two tests are one.
func (t *tunnel) testSaid(s *Session, m testMessage) {
	t.tests.mu.Lock()
	known := t.tests.last != nil && (m.ID == t.tests.id || m.ID == t.tests.merged)
	running := t.tests.last != nil && t.tests.last.Running
	t.tests.mu.Unlock()
	if !known {
		if running {
			t.tests.mu.Lock()
			t.tests.merged = m.ID
			t.tests.mu.Unlock()
		} else {
			t.test(s, m.ID)
		}
	}
	t.tests.mu.Lock()
	defer t.tests.mu.Unlock()
	for _, w := range m.Ways {
		i := slices.IndexFunc(t.tests.last.Ways, func(x DalanWayTest) bool { return x.Way == w.Way })
		if t.opens(w.Way) || w.State == TestRunning || i >= 0 && t.tests.last.Ways[i].State == w.State {
			continue
		}
		t.tests.put(w)
		if rank := slices.Index(wayNames[:], w.Way); rank >= 0 {
			s.judge(rank, w.State)
		}
	}
}

// probe opens one more connection over a way and has both ends send over it, without users' data.
func (t *tunnel) probe(s *Session, rank int) DalanWayTest {
	r := DalanWayTest{Way: wayName(rank), State: TestClosed}
	h := hello{Session: s.id, Path: probePaths + rand.Uint32N(probePaths), Probe: true}
	if t.cfg.Dial == "" {
		h.Path += backPaths
	}
	p, err := t.openWay(s, rank, h)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	defer s.Retire(p)
	late := time.After(probeWait)
	tick := time.NewTicker(tick)
	defer tick.Stop()
	for ended := false; ; {
		s.mu.Lock()
		passed := min(p.proved, p.heard)
		r.KB, r.LatencyMs = int64(passed)*testSize>>10, p.least.Milliseconds()
		s.mu.Unlock()
		if passed >= probeTests {
			r.State = TestWorks
			return r
		}
		if ended {
			r.State = TestStops
			return r
		}
		select {
		case <-p.gone:
			ended = true
		case <-late:
			ended = true
		case <-tick.C:
		}
	}
}

var errNotTesting = errors.New("the tunnel did not start the test")

var (
	errNoPing = errors.New("this server does not allow the panel to send pings")
	errNoRaw  = errors.New("this server does not allow the panel to send raw packets")
)

func (t *tunnel) openWay(s *Session, rank int, h hello) (*path, error) {
	switch rank {
	case rankUDP:
		first, count, err := t.cfg.udpRange()
		if err != nil {
			return nil, err
		}
		return t.joinPackets(s, rank, t.udp, first, count, h)
	case rankRaw:
		if t.raw == nil {
			return nil, errNoRaw
		}
		first, last, _ := ParsePorts(t.cfg.RawPorts)
		return t.joinPackets(s, rank, t.raw, first, last-first+1, h)
	case rankPing, rankPingBack:
		if t.ping == nil {
			return nil, errNoPing
		}
		return t.joinPackets(s, rank, t.ping, 1, 1, h)
	}
	to := t.port(rank)
	return t.joinPort(s, &to, h)
}

// judge follows a test: a way that passed carries users at once, without proving itself again, and one that stops
// carrying data gives them to another way before they notice.
func (s *Session) judge(rank int, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case state == TestWorks:
		s.trust[rank] = trust{}
		for _, p := range s.paths {
			if p.rank == rank {
				p.trial = false
			}
		}
	case state == TestStops && s.otherWay(rank):
		s.distrust(rank, time.Now())
	default:
		return
	}
	s.relevel()
	s.wake.Broadcast()
}
