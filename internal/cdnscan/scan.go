package cdnscan

import (
	"bytes"
	"cmp"
	"context"
	"math"
	"math/rand/v2"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// What one server of a CDN did.
const (
	Works   = "works"   // led to the server behind the CDN
	Answers = "answers" // answers itself, but the server behind it does not
	Silent  = "silent"  // does not answer
)

// The steps of a scan.
const (
	StepSearch  = "search"  // asks the ranges
	StepDeepen  = "deepen"  // asks more addresses beside those that work
	StepConfirm = "confirm" // asks the best ones again, with data
	StepDone    = "done"
)

const (
	// BatchSize is how many addresses one call of a Checker gets at most, and workers how many calls run at once.
	BatchSize = 16
	workers   = 4
	// More addresses are asked in the deepBlocks blocks that did best.
	deepBlocks = 24
	deepEach   = 12
	// confirmed is how many have to pass with data, out of at most maxConfirm that are tried for it.
	confirmed  = 32
	maxConfirm = 320
	// Keep is how many of the best addresses and ranges a scan shows.
	Keep = 32
	// mapCells is how many parts the map of a scan has at most, holdCheck how often a held scan looks whether to go on.
	mapCells  = 1400
	holdCheck = 200 * time.Millisecond
)

// The cells of the map of a scan, from the worst to the best that was seen in one.
const (
	cellWaiting = '0'
	cellSilent  = '1'
	cellAnswers = '2'
	cellWorks   = '3'
	cellProven  = '4' // got through every time, with data too
)

// CDNCheck is what one server of a CDN did when it was asked for a domain.
type CDNCheck struct {
	Address string `json:"address" example:"185.143.233.7"`
	State   string `json:"state" example:"works"`
	// LatencyMs is how long the whole way to the server behind the CDN took to open.
	LatencyMs int64  `json:"latencyMs" example:"240"`
	Error     string `json:"error" example:""`
	// Loaded says that data got through too, where that was asked for and the other end can tell.
	Loaded bool `json:"loaded" example:"true"`
}

// CDNAddress is a server of the CDN that works; Passed of Asked tries got through.
type CDNAddress struct {
	Address   string `json:"address" example:"185.143.233.7"`
	LatencyMs int64  `json:"latencyMs" example:"240"`
	Passed    int    `json:"passed" example:"3"`
	Asked     int    `json:"asked" example:"3"`
}

// CDNRange is how the servers of one block of 256 addresses did.
type CDNRange struct {
	Range string `json:"range" example:"185.143.233.0/24"`
	Works int    `json:"works" example:"41"`
	Asked int    `json:"asked" example:"256"`
}

// Progress is how far a scan is and what it found up to now.
type Progress struct {
	Step string
	// Done of Total addresses were asked for the first time, Closer of ToClose of them beside one that works.
	Done, Total     int
	Closer, ToClose int
	// Retested counts the tries with data, and Passed the addresses that got through one.
	Retested, Passed int
	// Whole says that every address of the ranges is asked, so there is no closer look.
	Whole       bool
	Percent     float64
	SecondsLeft int
	Rate        int    // addresses a second
	Cells       string // a digit for each part of the list, 0 (waiting) to 4 (got through every time)
	Works       int
	Answers     int
	Silent      int
	// Light says that some of Best were tested without data, which a filter can still stop.
	Light bool
	// Example is what one of the servers said that answer but lead nowhere.
	Example string
	Best    []CDNAddress // best first
	Ranges  []CDNRange   // most working servers first
}

// Checker asks some servers of a CDN at once, with load by sending data, and gives an answer for each in the same order.
type Checker func(ctx context.Context, addrs []netip.Addr, load bool) ([]CDNCheck, error)

// Scan is one run over the ranges of a CDN.
type Scan struct {
	ranges []netip.Prefix
	check  Checker

	mu     sync.Mutex
	now    Progress
	good   map[netip.Addr]*CDNAddress
	blocks map[netip.Prefix]*CDNRange
	cells  []byte
	places map[netip.Prefix]int // the cell of a block in a list that is only sampled
	spots  map[netip.Addr]int   // the cell of each address of the first round

	asked int           // tries that are over
	left  int           // tries of this round that are not
	later int           // tries of the second test with data, while the first one runs
	spent time.Duration // at work, up to since
	since time.Time     // zero while the scan is held or over

	paused, enough bool
}

// New prepares a scan of ranges.
func New(ranges []netip.Prefix, check Checker) *Scan {
	return &Scan{
		ranges: ranges, check: check, now: Progress{Step: StepSearch},
		good: map[netip.Addr]*CDNAddress{}, blocks: map[netip.Prefix]*CDNRange{},
		places: map[netip.Prefix]int{}, spots: map[netip.Addr]int{},
	}
}

// Pause holds the scan after the addresses it is asking now, or lets it go on.
func (s *Scan) Pause(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if on != s.paused && s.now.Step != StepDone {
		s.paused = on
		s.clock(!on)
	}
}

// Finish ends the search and goes on to test what it has found with data.
func (s *Scan) Finish() {
	s.Pause(false)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enough = true
}

// clock needs s.mu: it counts the time the scan is at work.
func (s *Scan) clock(run bool) {
	if !s.since.IsZero() {
		s.spent += time.Since(s.since)
	}
	s.since = time.Time{}
	if run {
		s.since = time.Now()
	}
}

// ahead needs s.mu: about how many tries are still to come.
func (s *Scan) ahead() int {
	n := s.left + s.later
	if s.now.Step == StepSearch && !s.now.Whole && !s.enough {
		n += deepEach * min(len(s.bestBlocks(deepBlocks)), deepBlocks)
	}
	if s.now.Step == StepSearch || s.now.Step == StepDeepen {
		n += min(len(s.good), BatchSize*workers) + min(len(s.good), confirmed)
	}
	return n
}

// measure needs s.mu. The share never goes back when more turns up to be tried.
func (s *Scan) measure() {
	if s.now.Step == StepDone {
		s.now.Percent, s.now.SecondsLeft = 100, 0
		return
	}
	ahead := s.ahead()
	if s.asked > 0 {
		s.now.Percent = max(s.now.Percent, 100*float64(s.asked)/float64(s.asked+ahead))
	}
	spent := s.spent
	if !s.since.IsZero() {
		spent += time.Since(s.since)
	}
	if s.asked > 0 && spent > 0 {
		rate := float64(s.asked) / spent.Seconds()
		s.now.Rate, s.now.SecondsLeft = int(math.Ceil(rate)), int(math.Ceil(float64(ahead)/rate))
	}
}

// Progress tells how far the scan is.
func (s *Scan) Progress() Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.measure()
	p := s.now
	p.Cells = string(s.cells)
	p.Best = make([]CDNAddress, 0, Keep)
	for _, a := range s.best(Keep) {
		p.Best = append(p.Best, *s.good[a])
	}
	p.Ranges = []CDNRange{}
	for _, b := range s.bestBlocks(Keep) {
		p.Ranges = append(p.Ranges, *s.blocks[b])
	}
	return p
}

// best needs s.mu: the addresses that failed least, the quickest first.
func (s *Scan) best(n int) []netip.Addr {
	out := make([]netip.Addr, 0, len(s.good))
	for a := range s.good {
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b netip.Addr) int {
		x, y := s.good[a], s.good[b]
		return cmp.Or(cmp.Compare(x.Asked-x.Passed, y.Asked-y.Passed), cmp.Compare(y.Passed, x.Passed), cmp.Compare(x.LatencyMs, y.LatencyMs), a.Compare(b))
	})
	return out[:min(n, len(out))]
}

// bestBlocks needs s.mu.
func (s *Scan) bestBlocks(n int) []netip.Prefix {
	var out []netip.Prefix
	for b, r := range s.blocks {
		if r.Works > 0 {
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int {
		return cmp.Or(cmp.Compare(s.blocks[b].Works, s.blocks[a].Works), a.Addr().Compare(b.Addr()))
	})
	return out[:min(n, len(out))]
}

// Run does the scan. What was found stays in Progress when ctx ends it early or the checker fails.
func (s *Scan) Run(ctx context.Context) error {
	first, whole := firstRound(s.ranges)
	s.mu.Lock()
	s.now.Whole, s.now.Total = whole, len(first)
	s.cells = bytes.Repeat([]byte{cellWaiting}, min(len(first), mapCells))
	for i, a := range first {
		s.spots[a] = i * len(s.cells) / len(first)
		s.places[blockOf(a)] = s.spots[a]
	}
	s.clock(!s.paused)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.clock(false)
	}()
	if err := s.round(ctx, StepSearch, first); err != nil {
		return err
	}
	if !whole && !s.hasEnough() {
		more := s.beside(first)
		s.mu.Lock()
		s.now.Total += len(more)
		s.now.ToClose = len(more)
		s.mu.Unlock()
		if err := s.round(ctx, StepDeepen, more); err != nil {
			return err
		}
	}
	if err := s.confirm(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now.Step = StepDone
	return nil
}

func (s *Scan) hasEnough() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enough
}

// confirm tries the quickest with data until enough pass, and those once more. A filter may freeze whole ranges.
func (s *Scan) confirm(ctx context.Context) error {
	s.mu.Lock()
	left := s.best(maxConfirm)
	s.later = min(len(left), confirmed)
	s.mu.Unlock()
	var passed []netip.Addr
	for len(left) > 0 && len(passed) < confirmed {
		n := min(len(left), BatchSize*workers)
		if err := s.round(ctx, StepConfirm, left[:n]); err != nil {
			return err
		}
		s.mu.Lock()
		for _, a := range left[:n] {
			if s.good[a] != nil {
				passed = append(passed, a)
			}
		}
		s.mu.Unlock()
		left = left[n:]
	}
	s.mu.Lock()
	s.later = 0
	s.mu.Unlock()
	return s.round(ctx, StepConfirm, passed[:min(len(passed), confirmed)])
}

// beside picks more addresses out of the blocks where one worked.
func (s *Scan) beside(asked []netip.Addr) []netip.Addr {
	seen := map[netip.Addr]bool{}
	for _, a := range asked {
		seen[a] = true
	}
	s.mu.Lock()
	blocks := s.bestBlocks(len(s.blocks))
	s.mu.Unlock()
	rand.Shuffle(len(blocks), func(i, j int) { blocks[i], blocks[j] = blocks[j], blocks[i] }) // one worked in each, so none is better yet
	var out []netip.Addr
	for _, b := range blocks[:min(len(blocks), deepBlocks)] {
		left := deepEach
		for _, i := range rand.Perm(size(b)) {
			a := address(number(b.Addr()) + uint32(i))
			if left == 0 {
				break
			}
			if !seen[a] && slices.ContainsFunc(s.ranges, func(p netip.Prefix) bool { return p.Contains(a) }) {
				out, left = append(out, a), left-1
			}
		}
	}
	return out
}

// round asks all of addrs once.
func (s *Scan) round(ctx context.Context, step string, addrs []netip.Addr) error {
	s.mu.Lock()
	s.now.Step, s.left = step, len(addrs)
	s.mu.Unlock()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	batches := make(chan []netip.Addr)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for batch := range batches {
				got, err := s.check(ctx, batch, step == StepConfirm)
				if err != nil {
					cancel(err)
					continue
				}
				s.take(step, batch, got)
			}
		})
	}
	for batch := range slices.Chunk(addrs, BatchSize) {
		if !s.goesOn(ctx, step) {
			break
		}
		batches <- batch
	}
	close(batches)
	wg.Wait()
	return context.Cause(ctx)
}

// goesOn waits while the scan is held, and says whether the round should ask more.
func (s *Scan) goesOn(ctx context.Context, step string) bool {
	for ctx.Err() == nil {
		s.mu.Lock()
		paused, over := s.paused, s.enough && step != StepConfirm
		s.mu.Unlock()
		if over {
			return false
		}
		if !paused {
			return true
		}
		select {
		case <-ctx.Done():
		case <-time.After(holdCheck):
		}
	}
	return false
}

func (s *Scan) take(step string, batch []netip.Addr, got []CDNCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range batch[:min(len(batch), len(got))] {
		s.asked++
		s.left--
		r := got[i]
		if step == StepConfirm {
			s.again(a, r)
			continue
		}
		s.now.Done++
		if step == StepDeepen {
			s.now.Closer++
		}
		b := blockOf(a)
		if s.blocks[b] == nil {
			s.blocks[b] = &CDNRange{Range: b.String()}
		}
		s.blocks[b].Asked++
		mark := byte(cellSilent)
		switch r.State {
		case Works:
			s.now.Works++
			s.blocks[b].Works++
			s.good[a] = &CDNAddress{Address: a.String(), LatencyMs: r.LatencyMs, Passed: 1, Asked: 1}
			mark = cellWorks
		case Answers:
			s.now.Answers++
			s.now.Example = cmp.Or(s.now.Example, r.Error)
			mark = cellAnswers
		default:
			s.now.Silent++
		}
		s.mark(a, mark)
	}
}

// mark needs s.mu: a cell shows the best that was seen in its part of the list.
func (s *Scan) mark(a netip.Addr, as byte) {
	at, ok := s.spots[a]
	if !ok {
		at = s.places[blockOf(a)]
	}
	s.cells[at] = max(s.cells[at], as)
}

// again needs s.mu. An address that fails the first time it gets data does not count as working any more.
func (s *Scan) again(a netip.Addr, r CDNCheck) {
	g := s.good[a]
	g.Asked++
	s.now.Retested++
	switch {
	case r.State == Works:
		g.Passed++
		g.LatencyMs = (g.LatencyMs*int64(g.Passed-1) + r.LatencyMs) / int64(g.Passed)
		s.now.Light = s.now.Light || !r.Loaded
		if g.Asked == 2 {
			s.now.Passed++
		} else if g.Passed == g.Asked {
			s.mark(a, cellProven)
		}
	case g.Asked == 2:
		delete(s.good, a)
		s.blocks[blockOf(a)].Works--
		s.now.Works--
		s.now.Answers++
		s.now.Example = r.Error // says more than one that never led anywhere
	}
}
