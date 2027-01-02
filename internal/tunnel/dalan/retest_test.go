package dalan

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// tested asks for a test at the end that writes status and gives the result by way.
func tested(t *testing.T, ask string, read ...string) []map[string]DalanWayTest {
	t.Helper()
	if st, err := AskTest(ask); err != nil || !st.Running {
		t.Fatalf("asked for a test: %+v, %v", st, err)
	}
	var out []map[string]DalanWayTest
	for _, path := range read {
		st := waitStatus(t, path, func(s *DalanStatus) bool { return s.Test != nil && !s.Test.Running && s.Test.Problem == "" })
		ways := map[string]DalanWayTest{}
		for _, w := range st.Test.Ways {
			ways[w.Way] = w
		}
		out = append(out, ways)
	}
	return out
}

func TestEveryWayIsTestedFromEitherEnd(t *testing.T) {
	for _, from := range []string{"entry", "exit"} {
		t.Run("from the "+from, func(t *testing.T) {
			e := newEnds(t, 2)
			e.withUDP(t)
			e.bothWays(t)
			middle := newCDN(t, e.entry.Listen)
			e.entry.CDN, e.exit.CDN = middle.addr, middle.addr
			e.entry.BackupListen, e.exit.BackupDial = freePort(t, "tcp"), freePort(t, "tcp") // nobody answers there
			e.gate.after.Store(12 << 10)                                                     // enough to connect, then nothing passes
			e.gate.up.Store(true)
			start(t, e.entry)
			start(t, e.exit)
			for _, path := range []string{e.entry.Status, e.exit.Status} {
				waitStatus(t, path, func(s *DalanStatus) bool { return s.Sending != "" && s.Receiving != "" })
			}
			ask := e.entry.Status
			if from == "exit" {
				ask = e.exit.Status
			}
			want := map[string]string{
				pathHTTPS: TestStops, pathBack: TestWorks, pathBackup: TestClosed, pathCDN: TestWorks, pathUDP: TestWorks,
			}
			for _, got := range tested(t, ask, e.entry.Status, e.exit.Status) {
				if len(got) != len(want) {
					t.Errorf("tested %v", got)
				}
				for way, state := range want {
					if got[way].State != state {
						t.Errorf("%s: %+v, want %s", way, got[way], state)
					}
				}
				if w := got[pathHTTPS]; w.KB > 12 {
					t.Errorf("%d KB passed a filter that lets 12 pass", w.KB)
				}
				if w := got[pathBackup]; !strings.Contains(w.Error, "refused") {
					t.Errorf("the closed port says %q", w.Error)
				}
			}
			waitStatus(t, e.entry.Status, uses(pathBack)) // an idle tunnel has not noticed the filter by itself
			echoes(t, dialUser(t, e.user), noise(1<<20), nil)
		})
	}
}

// running starts an end and gives the tunnel itself.
func running(t *testing.T, c Config) *tunnel {
	t.Helper()
	tn := newTunnel("", c, newDoors(), func(string) *tunnel { return nil })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = tn.run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return tn
}

func TestAWayThatPassesTheTestCarriesUsersAgain(t *testing.T) {
	e := newEnds(t, 2)
	e.withUDP(t)
	e.entry.Status = filepath.Join(t.TempDir(), "entry")
	ends := []*tunnel{running(t, e.entry), running(t, e.exit)}
	waitStatus(t, e.entry.Status, uses(pathHTTPS))
	for _, end := range ends {
		s := end.session(0)
		s.mu.Lock()
		s.distrust(rankHTTPS, time.Now())
		s.trust[rankHTTPS].need = 1 << 30 // it failed so often that it will not come back by itself
		s.relevel()
		s.mu.Unlock()
	}
	waitStatus(t, e.entry.Status, uses(pathUDP))
	if got := tested(t, e.entry.Status, e.entry.Status)[0]; got[pathHTTPS].State != TestWorks {
		t.Fatalf("HTTPS %+v", got[pathHTTPS])
	}
	waitStatus(t, e.entry.Status, uses(pathHTTPS))
}

func TestATestThatCannotStartSaysWhy(t *testing.T) {
	e := newEnds(t, 2)
	e.entry.Status = filepath.Join(t.TempDir(), "entry")
	end := running(t, e.entry)
	waitStatus(t, e.entry.Status, func(*DalanStatus) bool { return true })
	if st, err := AskTest(e.entry.Status); err != nil || st.Problem != TestTunnelDown {
		t.Fatalf("a test of a tunnel that is down gave %+v, %v", st, err)
	}

	mine, _ := tcpPair(t)
	s := end.newSession([16]byte{1})
	s.join(hello{Path: 1}, rankHTTPS, mine)
	s.mu.Lock()
	ping := s.pingRecord(newPath(1, rankHTTPS), pingSize)[recHead:][:leastPing] // what 0.8.3 sends
	_, ok := s.handle(newPath(2, rankHTTPS), recPing, ping)
	s.mu.Unlock()
	if !ok {
		t.Fatal("a ping of 0.8.3 was refused")
	}
	end.use(s)
	end.startTest()
	if got := end.tests.now(); got.Problem != TestOldPeer {
		t.Fatalf("a test with an old server at the other end gave %+v", got)
	}
}
