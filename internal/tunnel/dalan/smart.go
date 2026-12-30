package dalan

import (
	"slices"
	"time"
)

const (
	// A limit is believed when so many, and half, of the last troubled connections agree on it.
	keptTroubles = 12
	agreeing     = 4
	// smallestLimit is the least worth following: below it connections are gone before they are fast.
	smallestLimit = 512 << 10
	// moreBelow is the limit under which more connections share the load, since each is young and slow so often.
	moreBelow = 32 << 20
	moreTimes = 3

	slowWindow  = 500 * time.Millisecond
	slowWindows = 2
	slowShare   = 6
	lateAfter   = 200 * time.Millisecond
	heldAfter   = time.Second

	// stopAt is the part of the limit where a path stops taking data even when it is not replaced yet.
	stopAt     = 0.85
	stuckTicks = 10
	// fastEnough is what a connection must have reached before a fall in its speed says anything.
	fastEnough = 1 << 20
)

// probeEvery is how often one connection goes past the limit to see whether it is still there.
var probeEvery = 10 * time.Minute

type trouble struct {
	bytes      int64
	opened, at time.Time
}

// learner finds after how many bytes the line cuts a connection or slows it down.
type learner struct {
	seen  []trouble
	limit int64 // 0 is none known
	since time.Time
	probe *path
}

// trouble notes a connection that broke or slowed down after so many bytes.
func (l *learner) trouble(bytes int64, opened, at time.Time) {
	if bytes < smallestLimit {
		return
	}
	l.seen = append(l.seen, trouble{bytes, opened, at})
	if len(l.seen) > keptTroubles {
		l.seen = l.seen[1:]
	}
	sorted := slices.Clone(l.seen)
	slices.SortFunc(sorted, func(a, b trouble) int { return int(a.bytes - b.bytes) })
	need := max(agreeing, len(sorted)/2)
	for i := 0; i+need <= len(sorted); i++ {
		if group := sorted[i : i+need]; agree(group) {
			l.limit, l.since = group[0].bytes, at
			return
		}
	}
}

// agree asks for one size at different times: an outage hits connections of the same age at the same size too.
func agree(group []trouble) bool {
	if group[len(group)-1].bytes > group[0].bytes*5/4 {
		return false
	}
	return slices.ContainsFunc(group, func(a trouble) bool {
		return slices.ContainsFunc(group, func(b trouble) bool { return !b.opened.Before(a.at) })
	})
}

// share is how much path p may carry. Now and then a path that used it up may go past the limit, to see if it still holds.
func (l *learner) share(p *path, now time.Time) int64 {
	if l.limit == 0 {
		return 0
	}
	share := int64(float64(l.limit) * p.part)
	if l.probe == nil && p.bytes > share && now.Sub(l.since) > probeEvery {
		l.probe, l.since, p.freed, p.pingDue = p, now, true, true
	}
	if l.probe == p {
		return 2 * l.limit
	}
	return share
}

// ended is told of every path that is let go; a probe that got through its share proves the limit gone.
func (l *learner) ended(p *path) {
	if l.probe != p {
		return
	}
	l.probe = nil
	if !p.worn && p.bytes >= 2*l.limit {
		l.limit, l.seen = 0, nil
	}
}

// speed watches one path for a fall that its own past does not explain.
type speed struct {
	from  time.Time
	done  int64
	busy  time.Duration
	best  int64
	good  int64 // bytes done when it last was as fast as before
	slow  int
	start time.Time // of the write under way
	spent time.Duration
}

// slowed is asked at every tick. A path counts as slowed when it stays far below its best with data waiting,
// which shows in writes that block or in records whose arrival is reported late.
func (v *speed) slowed(done int64, late bool, now time.Time) bool {
	spent := v.spent
	if !v.start.IsZero() {
		spent += now.Sub(v.start)
	}
	took := now.Sub(v.from)
	if v.from.IsZero() || took < slowWindow {
		if v.from.IsZero() {
			v.from, v.done, v.busy, v.good = now, done, spent, done
		}
		return false
	}
	rate := int64(float64(done-v.done) / took.Seconds())
	full := late || spent-v.busy > took*3/4
	v.from, v.done, v.busy = now, done, spent
	if v.best = max(v.best, rate); !full || v.best < fastEnough || rate > v.best/slowShare {
		v.slow, v.good = 0, done
		return false
	}
	v.slow++
	return v.slow >= slowWindows
}

// late says whether the oldest record under way waits far longer than the line itself needs.
func (p *path) late(after time.Duration, now time.Time) bool {
	for _, e := range p.fifo {
		if e.asks {
			return now.Sub(e.at) > after+2*p.least
		}
	}
	return false
}

// behind says whether path p holds data back while most others deliver theirs in time.
func (s *Session) behind(p *path, now time.Time) bool {
	if !p.late(heldAfter, now) {
		return false
	}
	good, all := 0, 0
	for _, o := range s.paths {
		if o != p && o.rank == p.rank && o.passes() && !o.worn {
			all++
			if !o.late(lateAfter, now) {
				good++
			}
		}
	}
	return good > 0 && good >= all/2
}

// fill stops a path short of the limit, because replacing it takes a while. A probe may go on.
func (s *Session) fill(p *path) {
	limit := s.limitKB() << 10
	if s.smart && limit > 0 && !p.full && !p.freed && p.rank == rankHTTPS {
		p.full = p.bytes > int64(float64(limit)*stopAt)
	}
}

// unfill lets full paths go on when no other has come for a while: slow is better than nothing.
func (s *Session) unfill() {
	if s.level != rankHTTPS || s.choices() > 0 {
		s.stuck = 0
		return
	}
	if s.stuck++; s.stuck < stuckTicks {
		return
	}
	for _, p := range s.paths {
		p.full, p.freed, p.left = false, p.freed || p.full, false
	}
}

// wear marks a path as past its limit or left behind. The dialling end replaces it, so the other one tells it.
func (s *Session) wear(p *path, bytes int64, now time.Time) {
	if p.worn || p.retired || p.rank != rankHTTPS {
		return
	}
	// Far from a known limit it is rather the line that is slow, and a new connection would not help.
	p.worn = bytes >= s.limitKB()<<10/2
	if p.worn && s.choices() > 1 {
		p.full, p.left = true, true
		s.resend(p) // the word to let it go may crawl along on p itself, far behind what waits there
	}
	if s.dials {
		if s.smart {
			s.learner.trouble(bytes, p.opened, now)
		}
		return
	}
	s.control = append(s.control, &frame{buf: streamRecord(recWorn, p.id, uint64(bytes))})
	s.wake.Broadcast()
}

// spentShare says whether path p has to be replaced now.
func (s *Session) spentShare(p *path, now time.Time) bool {
	share := s.learner.share(p, now)
	return p.stalled || p.worn || share > 0 && p.bytes > share
}

// limitKB is the limit in use, as the dialling end knows it.
func (s *Session) limitKB() int64 {
	if s.dials {
		return s.learner.limit >> 10
	}
	return s.peerLimitKB
}
