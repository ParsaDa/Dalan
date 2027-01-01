package dalan

import "time"

const (
	// holdGain leaves room above what the line carries in one round trip, so that a line that got faster is noticed.
	holdGain  = 1.25
	holdLeast = 128 << 10
	// holdRounds is how many looks at the line the best speed is remembered for.
	holdRounds = 12
	// holdProof is how long holding back gets to shorten the queue, and holdRest the pause after it did not.
	holdProof = 2 * time.Second
	holdRest  = 30 * time.Second
)

// hold keeps the data under way near what the line carries. More only waits in a router's queue, where a click
// or a game waits behind it. It acts on a queue that is there, and gives up on one that others fill.
type hold struct {
	limit int // bytes that may be under way, 0 for no limit

	since     time.Time
	arrived   int
	most      int           // the most that was under way in this look
	used      time.Time     // when the limit last held something back
	shortest  time.Duration // of this look
	base      time.Duration // the round trip without a queue
	speeds    [holdRounds]float64
	look      int
	lately    [3]carriedIn
	queued    int // looks in a row that found a queue
	full      int // looks in a row without spare room on the line
	proof     time.Time
	restUntil time.Time
}

// carriedIn is what arrived in one look.
type carriedIn struct {
	bytes int
	took  time.Duration
}

func together(looks [3]carriedIn) float64 {
	var sum carriedIn
	for _, l := range looks {
		sum.bytes, sum.took = sum.bytes+l.bytes, sum.took+l.took
	}
	return float64(sum.bytes) / sum.took.Seconds()
}

// sample notes a record that took d to be confirmed.
func (h *hold) sample(d time.Duration) {
	if h.shortest == 0 || d < h.shortest {
		h.shortest = d
	}
}

func (h *hold) best() float64 {
	m := 0.0
	for _, v := range h.speeds {
		m = max(m, v)
	}
	return m
}

// step looks at the line once enough of it was seen.
func (h *hold) step(now time.Time) {
	took := now.Sub(h.since)
	if took < max(tick, h.shortest) {
		return
	}
	short, arrived, most := h.shortest, h.arrived, h.most
	h.since, h.shortest, h.arrived, h.most = now, 0, 0, 0
	if short > 0 && (h.base == 0 || short < h.base) {
		h.base = short
	}
	if short == 0 || took > 20*(tick+short) { // nothing was sent for a while
		return
	}
	// While less was sent than allowed, the speed says what users wanted, not what the line can do.
	// A record that came late holds up what follows, which then arrives at once; three looks together even that out.
	h.lately[1], h.lately[2], h.lately[0] = h.lately[0], h.lately[1], carriedIn{arrived, took}
	if v := together(h.lately); h.limit == 0 || most >= h.limit || v > h.best() {
		h.speeds[h.look%holdRounds] = v
		h.look++
	}
	carried := h.best() * h.base.Seconds() // what the line holds without a queue
	if h.limit == 0 {
		if short-h.base > h.base/2+8*time.Millisecond && most > 2*holdLeast && float64(most) > holdGain*carried {
			h.queued++
		} else {
			h.queued = 0
		}
		if h.queued < 2 || now.Before(h.restUntil) {
			return
		}
		h.limit, h.queued, h.used, h.proof = max(int(holdGain*carried), most/2), 0, now, now.Add(holdProof)
		return
	}
	if most < h.limit {
		if now.Sub(h.used) > holdRest { // the line may be another by now
			h.limit, h.queued = 0, 0
		}
		return
	}
	h.used = now
	// Its own spare room makes a short queue as well.
	own := time.Duration(float64(h.limit)/h.best()*float64(time.Second)) - h.base
	if short-h.base > max(h.base/2, own*3/2)+8*time.Millisecond {
		h.queued++
	} else {
		h.queued = 0
	}
	switch {
	case h.queued >= 3 && now.After(h.proof): // the queue is not of this tunnel, or the line itself got longer
		h.limit, h.queued, h.base, h.restUntil = 0, 0, short, now.Add(holdRest)
	case short-h.base < max(h.base/5, 5*time.Millisecond): // the line has room, or loses packets and needs more under way
		h.limit += h.limit / 4
		h.full = 0
	default:
		if h.full++; h.full >= 2 { // one late look is no queue yet
			h.limit = max(int(holdGain*carried), holdLeast, h.limit*3/5)
		}
	}
}
