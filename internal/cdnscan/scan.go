package cdnscan

import (
	"cmp"
	"context"
	"math/rand/v2"
	"net/netip"
	"slices"
	"sync"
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
	Step        string
	Done, Total int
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
}

// New prepares a scan of ranges.
func New(ranges []netip.Prefix, check Checker) *Scan {
	return &Scan{
		ranges: ranges, check: check, now: Progress{Step: StepSearch},
		good: map[netip.Addr]*CDNAddress{}, blocks: map[netip.Prefix]*CDNRange{},
	}
}

// Progress tells how far the scan is.
func (s *Scan) Progress() Progress {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.now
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
	if err := s.round(ctx, StepSearch, first); err != nil {
		return err
	}
	if !whole {
		if err := s.round(ctx, StepDeepen, s.beside(first)); err != nil {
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

// confirm tries the quickest with data until enough pass, and those once more. A filter may freeze whole ranges.
func (s *Scan) confirm(ctx context.Context) error {
	s.mu.Lock()
	left := s.best(maxConfirm)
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
	s.now.Step, s.now.Done, s.now.Total = step, 0, len(addrs)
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
		if ctx.Err() != nil {
			break
		}
		batches <- batch
	}
	close(batches)
	wg.Wait()
	return context.Cause(ctx)
}

func (s *Scan) take(step string, batch []netip.Addr, got []CDNCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range batch[:min(len(batch), len(got))] {
		s.now.Done++
		r := got[i]
		if step == StepConfirm {
			s.again(a, r)
			continue
		}
		b := blockOf(a)
		if s.blocks[b] == nil {
			s.blocks[b] = &CDNRange{Range: b.String()}
		}
		s.blocks[b].Asked++
		switch r.State {
		case Works:
			s.now.Works++
			s.blocks[b].Works++
			s.good[a] = &CDNAddress{Address: a.String(), LatencyMs: r.LatencyMs, Passed: 1, Asked: 1}
		case Answers:
			s.now.Answers++
			s.now.Example = cmp.Or(s.now.Example, r.Error)
		default:
			s.now.Silent++
		}
	}
}

// again needs s.mu. An address that fails the first time it gets data does not count as working any more.
func (s *Scan) again(a netip.Addr, r CDNCheck) {
	g := s.good[a]
	g.Asked++
	switch {
	case r.State == Works:
		g.Passed++
		g.LatencyMs = (g.LatencyMs*int64(g.Passed-1) + r.LatencyMs) / int64(g.Passed)
		s.now.Light = s.now.Light || !r.Loaded
	case g.Asked == 2:
		delete(s.good, a)
		s.blocks[blockOf(a)].Works--
		s.now.Works--
		s.now.Answers++
		s.now.Example = r.Error // says more than one that never led anywhere
	}
}
