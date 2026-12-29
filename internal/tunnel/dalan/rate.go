package dalan

import "time"

const (
	packetSize  = 1340
	startWindow = 32 * packetSize
	leastWindow = 4 * packetSize
	startGain   = 2.77
	// bwRounds is how many round trips the best delivery rate is remembered for.
	bwRounds   = 10
	rttMemory  = 10 * time.Second
	rttProbe   = 200 * time.Millisecond
	burstAhead = 2 * time.Millisecond
)

type rateState int

const (
	starting rateState = iota
	draining
	cruising
)

// cruise is the pace over eight round trips: a little faster to find new room, then slower to empty the queue.
var cruise = [8]float64{1.25, 0.75, 1, 1, 1, 1, 1, 1}

// rate sets the speed from what arrives, in the manner of BBR. Loss alone never slows it: on filtered lines
// packets vanish whether the line is full or not.
type rate struct {
	limit     float64 // bytes per second, 0 for none
	state     rateState
	inFlight  int
	delivered int64
	at        time.Time
	firstSent time.Time
	idleUntil int64

	round     uint64
	roundEnds int64
	best      [bwRounds]float64
	full      float64
	fullFor   int

	srtt, rttvar time.Duration
	minRTT       time.Duration
	minAt        time.Time
	probing      time.Time
	step         int
	stepAt       time.Time
}

// departure is what the rate has to know of a packet when its arrival is reported.
type departure struct {
	at, deliveredAt, firstSent time.Time
	delivered                  int64
	size                       int
	idle                       bool
}

func (r *rate) bandwidth() float64 {
	m := 0.0
	for _, b := range r.best {
		m = max(m, b)
	}
	return m
}

func (r *rate) gain() float64 {
	switch r.state {
	case starting:
		return startGain
	case draining:
		return 1 / startGain
	}
	return cruise[r.step]
}

// pace is the sending speed in bytes per second.
func (r *rate) pace() float64 {
	bw := r.bandwidth()
	if bw == 0 {
		bw = startWindow / max(r.srtt, 10*time.Millisecond).Seconds()
	}
	if p := r.gain() * bw; r.limit == 0 || p < r.limit {
		return p
	}
	return r.limit
}

// window is how much may be under way unconfirmed.
func (r *rate) window(now time.Time) int {
	bw := r.bandwidth()
	if bw == 0 {
		return startWindow
	}
	bdp := bw * r.minRTT.Seconds()
	w := 2*bdp + bw*(3*ackDelay).Seconds()
	switch {
	case now.Before(r.probing):
		w = bdp / 2
	case r.state == starting:
		w = startGain * bdp
	}
	return max(int(w), leastWindow)
}

func (r *rate) depart(now time.Time, size int) departure {
	if r.inFlight == 0 {
		r.at, r.firstSent = now, now
	}
	r.inFlight += size
	return departure{now, r.at, r.firstSent, r.delivered, size, r.delivered < r.idleUntil}
}

// idle marks that the sender had nothing to send while the line had room, so that a low rate is not taken
// for a slow line.
func (r *rate) idle() {
	if float64(r.inFlight) < r.bandwidth()*r.minRTT.Seconds()*3/4 || r.bandwidth() == 0 {
		r.idleUntil = r.delivered + int64(r.inFlight) + 1
	}
}

func (r *rate) lose(size int) { r.inFlight -= size }

// arrive takes the newest packet of a report and how many bytes the report confirmed.
func (r *rate) arrive(now time.Time, d departure, bytes, inFlight int, delay time.Duration) {
	r.inFlight -= inFlight
	r.delivered += int64(bytes)
	r.measure(now, now.Sub(d.at), delay)
	span := max(now.Sub(d.deliveredAt), d.at.Sub(d.firstSent), time.Millisecond)
	r.at, r.firstSent = now, d.at
	got := float64(r.delivered-d.delivered) / span.Seconds()
	if d.delivered >= r.roundEnds {
		r.roundEnds = r.delivered
		if !d.idle { // the best rate outlives a pause
			r.round++
			r.best[r.round%bwRounds] = 0
			r.turn()
		}
	}
	if !d.idle || got > r.bandwidth() {
		slot := &r.best[r.round%bwRounds]
		*slot = max(*slot, got)
	}
	r.advance(now)
}

func (r *rate) measure(now time.Time, rtt, delay time.Duration) {
	if rtt > delay+r.minRTT {
		rtt -= delay
	}
	if r.srtt == 0 {
		r.srtt, r.rttvar = rtt, rtt/2
	}
	r.rttvar += ((rtt - r.srtt).Abs() - r.rttvar) / 4
	r.srtt += (rtt - r.srtt) / 8
	if r.minRTT == 0 || rtt <= r.minRTT {
		r.minRTT, r.minAt = rtt, now
	} else if now.Sub(r.minAt) > rttMemory && r.state == cruising {
		r.probing = now.Add(rttProbe + rtt)
		r.minRTT, r.minAt = rtt, now
	}
}

// turn ends the start once three round trips brought no more speed.
func (r *rate) turn() {
	if r.state != starting {
		return
	}
	if bw := r.bandwidth(); bw > r.full*1.25 {
		r.full, r.fullFor = bw, 0
		return
	}
	if r.fullFor++; r.fullFor >= 3 {
		r.state = draining
	}
}

func (r *rate) advance(now time.Time) {
	switch {
	case r.state == draining && float64(r.inFlight) <= r.bandwidth()*r.minRTT.Seconds():
		r.state, r.step, r.stepAt = cruising, 2, now
	case r.state == cruising && now.Sub(r.stepAt) > r.minRTT:
		r.step, r.stepAt = (r.step+1)%len(cruise), now
		if bw := r.bandwidth(); r.step == 3 {
			if bw > r.full*1.15 { // the last push found room, so there may be much more: start again
				r.state, r.fullFor = starting, 0
			}
			r.full = bw
		}
	}
}

// silence is how long to wait for news of a packet when nothing sent after it has arrived either.
func (r *rate) silence() time.Duration { return r.srtt + max(4*r.rttvar, 100*time.Millisecond) }
