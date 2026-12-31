package dnstunnel

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

//go:embed resolvers.txt
var builtIn string

// The states of a resolver on the page.
const (
	StateMain    = "main"
	StateWeak    = "weak"
	StateResting = "resting"
)

const (
	probeTimeout = 4 * time.Second
	smallAnswer  = 120
	bigAnswer    = 1000
	// weakLoss, slowAnswer and maxFails draw the lines between the states.
	weakLoss   = 0.25
	slowAnswer = 1500 * time.Millisecond
	maxFails   = 2
	// wanted is how many resolvers the engines share, enough when that is less than one could use.
	wanted = 32
	enough = 8
)

// timing is what tests make faster.
type timing struct {
	betweenProbes, recheck, search, searchSoon, health, statusEvery time.Duration
}

var defaultTiming = timing{
	betweenProbes: 40 * time.Millisecond, recheck: time.Minute, search: time.Hour, searchSoon: 3 * time.Minute,
	health: 15 * time.Second, statusEvery: 2 * time.Second,
}

// recordTypes are tried in this order; the first that passes is the one that carries most.
var recordTypes = []struct {
	name string
	id   uint16
}{{"txt", dns.TypeTXT}, {"https", dns.TypeHTTPS}, {"null", dns.TypeNULL}, {"cname", dns.TypeCNAME}}

// resolver is what the probes found out about one.
type resolver struct {
	addr   string
	own    bool
	delay  time.Duration // smoothed
	loss   float64       // smoothed share of probes without an answer
	fails  int           // checks in a row in which nothing came back
	record string        // the best record type that passed
	size   int           // the largest answer that passed
	seen   time.Time
}

func (r *resolver) state() string {
	switch {
	case r.record == "" || r.fails >= maxFails:
		return StateResting
	case r.size < bigAnswer || r.loss > weakLoss || r.delay > slowAnswer:
		return StateWeak
	}
	return StateMain
}

// Set is what the engines work with: the best resolvers and the record type that most of them pass.
type Set struct {
	Record string
	Vay    []string // pass Record
	Master []string // pass TXT, the only type of MasterDNS
}

// pool measures resolvers from here with questions that only the exit can answer.
type pool struct {
	cfg    Config
	domain string
	pace   timing

	mu      sync.Mutex
	byAddr  map[string]*resolver
	set     Set
	done    int // of the search that runs, and out of how many
	total   int
	changed chan struct{}
}

func newPool(cfg Config, pace timing) *pool {
	p := &pool{cfg: cfg, domain: cfg.domains()[0], pace: pace, byAddr: map[string]*resolver{}, changed: make(chan struct{}, 1)}
	for _, r := range cfg.Resolvers {
		if addr, err := CleanResolver(r); err == nil {
			p.byAddr[addr] = &resolver{addr: addr, own: true}
		}
	}
	return p
}

// candidates lists own resolvers first, then those that worked before, then the built-in ones.
func (p *pool) candidates() []string {
	var out []string
	add := func(s string) {
		if addr, err := CleanResolver(s); err == nil && !slices.Contains(out, addr) {
			out = append(out, addr)
		}
	}
	for _, r := range p.cfg.Resolvers {
		add(r)
	}
	if p.cfg.OnlyOwn {
		return out
	}
	var known []string
	if raw, err := os.ReadFile(p.cfg.Known); err == nil && json.Unmarshal(raw, &known) == nil {
		for _, r := range known {
			add(r)
		}
	}
	var rest []string
	for line := range strings.Lines(builtIn) {
		if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
			rest = append(rest, line)
		}
	}
	// The first 32 are well known; the order of the others differs from server to server.
	rand.Shuffle(len(rest)-32, func(i, j int) { rest[32+i], rest[32+j] = rest[32+j], rest[32+i] })
	for _, r := range rest {
		add(r)
	}
	return out
}

// Run searches for resolvers and keeps the good ones measured until ctx ends.
func (p *pool) Run(ctx context.Context) {
	var busy sync.WaitGroup
	defer busy.Wait()
	busy.Go(func() {
		for ctx.Err() == nil {
			p.search(ctx)
			pause := p.pace.search
			if p.countUsable() < enough {
				pause = p.pace.searchSoon
			}
			wait(ctx, pause)
		}
	})
	for ctx.Err() == nil {
		wait(ctx, p.pace.recheck)
		p.recheck(ctx)
	}
}

func (p *pool) countUsable() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.set.Vay)
}

// search measures every candidate once, evenly spread so that it looks like a busy office and not like a flood.
func (p *pool) search(ctx context.Context) {
	p.check(ctx, p.candidates(), true)
	p.save()
}

func (p *pool) recheck(ctx context.Context) {
	p.mu.Lock()
	var addrs []string
	for addr, r := range p.byAddr {
		if r.state() != StateResting || r.own || r.fails < 2*maxFails {
			addrs = append(addrs, addr)
		}
	}
	p.mu.Unlock()
	p.check(ctx, addrs, false)
	p.save()
}

func (p *pool) check(ctx context.Context, addrs []string, isSearch bool) {
	count := func(done, total int) {
		if isSearch {
			p.mu.Lock()
			p.done, p.total = done, total
			p.mu.Unlock()
		}
	}
	count(0, len(addrs))
	var busy sync.WaitGroup
	defer busy.Wait()
	for i, addr := range addrs {
		if ctx.Err() != nil {
			return
		}
		busy.Go(func() { p.measure(ctx, addr) })
		count(i+1, len(addrs))
		wait(ctx, p.pace.betweenProbes)
	}
}

// measure asks a resolver for a small and a large answer, and tries other record types when TXT does not pass.
func (p *pool) measure(ctx context.Context, addr string) {
	p.mu.Lock()
	first := ""
	if r := p.byAddr[addr]; r != nil {
		first = r.record
	}
	p.mu.Unlock()
	found := resolver{addr: addr, seen: time.Now()}
	sent, lost := 0, 0
	for _, t := range recordTypes {
		if first != "" && t.name != first {
			continue
		}
		var small, big time.Duration
		var smallErr, bigErr error
		var both sync.WaitGroup
		both.Go(func() { small, smallErr = ask(ctx, addr, p.cfg.Secret, p.domain, t.id, smallAnswer) })
		if t.id != dns.TypeCNAME {
			both.Go(func() { big, bigErr = ask(ctx, addr, p.cfg.Secret, p.domain, t.id, bigAnswer) })
		} else {
			bigErr = errNotOurs
		}
		both.Wait()
		sent, lost = sent+1, lost+1
		if smallErr == nil || bigErr == nil {
			lost--
			found.record, found.delay, found.size = t.name, max(small, big), smallAnswer
			if smallErr == nil {
				found.delay = small
			}
			if bigErr == nil {
				found.size = bigAnswer
			}
			break
		}
	}
	if ctx.Err() == nil {
		p.learn(found)
	}
}

func (p *pool) learn(found resolver) {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.byAddr[found.addr]
	if found.record == "" {
		if r == nil { // most of the built-in list never answers; only what once worked is worth showing
			return
		}
		r.fails++
		r.loss = 0.7*r.loss + 0.3
		if r.fails >= maxFails {
			r.record = "" // it may pass another type now
		}
	} else {
		if r == nil {
			r = &resolver{addr: found.addr}
			p.byAddr[found.addr] = r
		}
		if r.seen.IsZero() {
			r.delay = found.delay
		}
		r.delay = (3*r.delay + found.delay) / 4
		r.loss *= 0.7
		r.fails, r.record, r.size, r.seen = 0, found.record, found.size, found.seen
	}
	p.choose()
}

// choose makes the set of the engines anew; the caller holds the lock.
func (p *pool) choose() {
	var usable []*resolver
	for _, r := range p.byAddr {
		if r.state() != StateResting {
			usable = append(usable, r)
		}
	}
	rank := func(r *resolver) int {
		if r.state() == StateMain {
			return 0
		}
		return 1
	}
	slices.SortFunc(usable, func(a, b *resolver) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.delay, b.delay), cmp.Compare(a.addr, b.addr))
	})
	next := Set{Record: commonRecord(usable)}
	for i, r := range usable {
		weak := r.state() == StateWeak && i >= enough // the weak ones help only while there are few others
		if r.record == next.Record && !weak && len(next.Vay) < wanted {
			next.Vay = append(next.Vay, r.addr)
		}
		if r.record == "txt" && !weak && len(next.Master) < wanted {
			next.Master = append(next.Master, r.addr)
		}
	}
	if next.Record == p.set.Record && sameMembers(next.Vay, p.set.Vay) && sameMembers(next.Master, p.set.Master) {
		return
	}
	p.set = next
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

// commonRecord is the first type that at least half of them pass, else the most common one.
func commonRecord(usable []*resolver) (best string) {
	most := 0
	for _, t := range recordTypes {
		n := 0
		for _, r := range usable {
			if r.record == t.name {
				n++
			}
		}
		if n > most {
			best, most = t.name, n
		}
		if 2*most >= len(usable) {
			break
		}
	}
	return best
}

func sameMembers(a, b []string) bool {
	a, b = slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b))
	return slices.Equal(a, b)
}

// Set gives the resolvers of the engines now.
func (p *pool) Set() Set {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.set
}

func (p *pool) save() {
	set := p.Set()
	if p.cfg.Known == "" || len(set.Vay) == 0 {
		return
	}
	if raw, err := json.Marshal(set.Vay); err == nil {
		_ = os.WriteFile(p.cfg.Known, raw, 0o600)
	}
}
