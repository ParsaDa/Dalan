package dalan

import "time"

// The ways through, best first. New data goes to the best rank that has a path passing data.
const (
	rankHTTPS  = iota
	rankBack   // HTTPS dialled by the end that otherwise listens
	rankBackup // HTTPS on the backup port
	rankCDN    // WebSocket through a CDN, which costs money and time
	rankUDP
	rankRaw // TCP packets of no connection, which nothing in between keeps track of
	rankPing
	rankPingBack
	ranks
)

// wireRanks are the ranks as pings name them: the numbers of 0.8.2, and new ones.
var wireRanks = [ranks + 1]byte{rankHTTPS: 0, rankBack: 5, rankBackup: 4, rankCDN: 7, rankUDP: 1, rankPing: 2, rankPingBack: 6, rankRaw: 8, ranks: 3}

const (
	testSize     = 1200
	testsPerTick = 8
	leastPing    = 10            // rank, the limit in KB as uint32, 1 for a path that may pass it, number as uint32
	pingSize     = leastPing + 1 // and 1 from an end that can test its ways, since 0.8.4
	firstTests   = 64
	moreTests    = 4
	lastTests    = 4096
	// calm is how long a rank has to hold for its failures to be forgotten.
	calm = 2 * time.Minute
	// A rank whose paths fail this often is left even while its newest ones still pass.
	manyFailures = 4
	failuresIn   = 8 * time.Second
)

// trust is what a rank has to show after it failed: need test packets arriving, moreTests times as many each time.
type trust struct {
	need     int
	lostAt   time.Time
	failures []time.Time
}

func (p *path) passes() bool { return !p.probe && !p.stalled && !p.retired && !p.dead }

// carries says whether a path takes users' data now.
func (s *Session) carries(p *path) bool {
	if !p.passes() {
		return false
	}
	return p.rank == s.level && !p.trial && !p.full || s.level == ranks
}

// relevel finds the best rank with a trusted path. A rank that lost its last one must prove itself again.
func (s *Session) relevel() {
	best := ranks
	for _, p := range s.paths {
		if p.passes() && !p.trial {
			best = min(best, p.rank)
		}
	}
	now := time.Now()
	if best < ranks { // with no other way through there is nothing to protect
		for r := s.level; r < best; r++ {
			s.distrust(r, now)
		}
	}
	if best != s.level {
		s.level, s.hold = best, hold{} // another way has another delay
		s.moved(true, best)
		for _, p := range s.paths {
			p.pingDue = true
		}
		s.wake.Broadcast()
	}
}

// failed counts the trusted paths a rank lost lately. A filter that cuts each connection after some packets
// lets fresh ones pass for a moment, so there is always a good one.
func (s *Session) failed(p *path) {
	if p.trial || p.probe || !s.otherWay(p.rank) {
		return
	}
	t, now := &s.trust[p.rank], time.Now()
	t.failures = append(t.failures, now)
	for now.Sub(t.failures[0]) > failuresIn {
		t.failures = t.failures[1:]
	}
	if len(t.failures) >= manyFailures {
		s.distrust(p.rank, now)
	}
}

func (s *Session) otherWay(rank int) bool {
	for _, p := range s.paths {
		if p.rank != rank && p.passes() && !p.trial {
			return true
		}
	}
	return false
}

func (s *Session) distrust(rank int, now time.Time) {
	t := &s.trust[rank]
	if t.need == 0 || now.Sub(t.lostAt) > calm {
		t.need = firstTests
	} else {
		t.need = min(t.need*moreTests, lastTests)
	}
	t.lostAt, t.failures = now, nil
	for _, p := range s.paths {
		if p.rank == rank {
			p.trial, p.tested = true, 0
		}
	}
}

// rtt is the round trip of the slowest path in use, waiting in queues included.
func (s *Session) rtt() time.Duration {
	var most time.Duration
	for _, p := range s.paths {
		if s.carries(p) {
			most = max(most, p.rtt)
		}
	}
	return most
}
