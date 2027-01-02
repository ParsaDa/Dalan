package dnstunnel

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const (
	scanRounds    = 4
	scanFinalists = 200
	// ScanBest is how many of the best a scan shows while it runs.
	ScanBest = 64
	// ScanCells is how many parts of a list the map of a scan has.
	ScanCells = 1400
	// measuring is about how long the closer look at the finalists takes, for the time that is left.
	measuring = 16 * time.Second
	scanTick  = 10 * time.Millisecond
)

// The cells of the map of a scan, from the worst to the best that was seen in one.
const (
	CellWaiting = '0'
	CellSilent  = '1'
	CellAlive   = '2'
	CellReaches = '3'
	CellChosen  = '4'
)

// ScanProgress is how far a scan is.
type ScanProgress struct {
	Done, Total, Repeats uint64
	Alive                uint64 // answered anything at all
	Tried                uint64 // of those, how many were asked for the exit in every way
	Found                uint64 // reached the exit
	Measuring            bool
	Measured, ToMeasure  int
	Rate                 int // addresses a second now
	Percent              float64
	SecondsLeft          int
	Cells                string
	Best                 []DNSResolver // best first
}

// question is one probe on its way; its answer carries the same id.
type question struct {
	nonce  string
	record int // place in recordTypes
}

// knock is an address that was asked and has until the end of its time to answer.
type knock struct {
	at     uint64 // place in the order of the scan
	sent   time.Time
	id     uint16 // of the first question, the others count on from it
	asked  []question
	delays [4]time.Duration // by place in recordTypes
	alive  bool
}

type find struct {
	addr   string
	at     uint64
	record int
	delay  time.Duration
}

// Scan asks every address of a list for the exit of a tunnel and measures the best ones closely.
type Scan struct {
	list           *Addresses
	secret, domain string
	pace           int

	mu       sync.Mutex
	waiting  map[netip.AddrPort]*knock
	again    []netip.AddrPort // alive, and next to be asked in every way
	places   map[netip.AddrPort]uint64
	progress ScanProgress
	cells    []byte
	finds    []find
	asked    uint64   // questions to addresses so far, second ones included
	samples  []uint64 // asked of the last seconds
	paused   bool
	enough   bool
	judge    *pool // measures the finalists
}

// NewScan prepares a scan that asks pace addresses a second.
func NewScan(list *Addresses, secret, domain string, pace int) *Scan {
	return &Scan{
		list: list, secret: secret, domain: domain, pace: max(pace, 1),
		waiting: map[netip.AddrPort]*knock{}, places: map[netip.AddrPort]uint64{},
		progress: ScanProgress{Total: list.Total(), Repeats: list.Repeats},
		cells:    bytes.Repeat([]byte{CellWaiting}, int(min(list.Total(), ScanCells))),
	}
}

// Pause holds a scan where it is, or lets it go on.
func (s *Scan) Pause(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = on
}

// Finish ends the search and goes on with what it has found.
func (s *Scan) Finish() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enough, s.paused = true, false
}

// Progress tells how far the scan is.
func (s *Scan) Progress() ScanProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.progress
	p.Cells = string(s.cells)
	if len(s.samples) > 1 && !p.Measuring && !s.paused {
		p.Rate = int(s.samples[len(s.samples)-1]-s.samples[0]) / (len(s.samples) - 1)
	}
	rate := float64(s.pace)
	if p.Rate > 0 {
		rate = float64(p.Rate)
	}
	look := 0.0
	if p.ToMeasure > 0 {
		look = float64(p.Measured) / float64(p.ToMeasure)
	}
	searched := float64(p.Done) / float64(p.Total)
	if p.Measuring {
		searched = 1
	}
	whole := float64(p.Total)/float64(s.pace) + probeTimeout.Seconds()
	p.Percent = 100 * (whole*searched + measuring.Seconds()*look) / (whole + measuring.Seconds())
	p.SecondsLeft = int(float64(p.Total)*(1-searched)/rate + measuring.Seconds()*(1-look) + 0.5)
	if s.judge != nil {
		p.Best = s.judge.list()
	} else {
		for _, f := range s.best(ScanBest) {
			p.Best = append(p.Best, DNSResolver{Addr: f.addr, State: StateWeak, DelayMs: f.delay.Milliseconds(), Record: recordTypes[f.record].name})
		}
	}
	p.Best = p.Best[:min(len(p.Best), ScanBest)]
	return p
}

// best gives the fastest finds; the caller holds the lock.
func (s *Scan) best(n int) []find {
	slices.SortFunc(s.finds, func(a, b find) int { return cmp.Or(cmp.Compare(a.delay, b.delay), cmp.Compare(a.addr, b.addr)) })
	return s.finds[:min(len(s.finds), n)]
}

// Run does the scan and gives the resolvers worth using, best first. Without ctx there is no result.
func (s *Scan) Run(ctx context.Context) []DNSResolver {
	s.search(ctx)
	if ctx.Err() != nil {
		return nil
	}
	return s.measure(ctx)
}

// search asks the whole list through one socket for each kind of address, however long the list is.
func (s *Scan) search(ctx context.Context) {
	var socks [2]*net.UDPConn
	var readers sync.WaitGroup
	for i, network := range []string{"udp4", "udp6"} {
		c, err := net.ListenUDP(network, nil)
		if err != nil {
			continue // a server without IPv6 finds no resolver there
		}
		_ = c.SetReadBuffer(4 << 20)
		socks[i] = c
		readers.Go(func() { s.listen(c) })
	}
	defer func() {
		for _, c := range socks {
			if c != nil {
				_ = c.Close()
			}
		}
		readers.Wait()
	}()

	// A step without a common factor visits every address once, far from the one before.
	total := s.list.Total()
	step := uint64(float64(total)*0.618) + 1
	for gcd(step, total) != 1 {
		step++
	}
	place, sent, budget := uint64(0), uint64(0), 0.0
	if total > 1 {
		place = rand.Uint64N(total)
	}
	ticks := time.NewTicker(scanTick)
	defer ticks.Stop()
	last := time.Now()
	for tick := 0; ; tick++ {
		select {
		case <-ctx.Done():
			return
		case <-ticks.C:
		}
		now := time.Now()
		gone := now.Sub(last)
		last = now
		if tick%5 == 0 {
			s.expire(now)
		}
		s.mu.Lock()
		if tick%100 == 0 {
			s.samples = append(s.samples, s.asked)
			s.samples = s.samples[max(0, len(s.samples)-6):]
		}
		enough, paused := s.enough, s.paused
		over := sent == total && len(s.waiting) == 0 && len(s.again) == 0
		s.mu.Unlock()
		if enough || over {
			return
		}
		if paused {
			continue
		}
		budget = min(budget+gone.Seconds()*float64(s.pace), float64(s.pace)/5+1)
		for ; budget >= 1; budget-- {
			s.mu.Lock()
			var addr netip.AddrPort
			everyWay := len(s.again) > 0
			if everyWay {
				addr, s.again = s.again[0], s.again[1:]
			} else if sent < total {
				addr = s.list.At(place)
				s.places[addr] = sent
				place, sent = (place+step)%total, sent+1
			} else {
				s.mu.Unlock()
				break
			}
			s.mu.Unlock()
			s.ask(socks, addr, everyWay)
		}
	}
}

func gcd(a, b uint64) uint64 {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// ask sends the questions of one address: first whether anybody is there along with the two likeliest
// probes, then a probe of every type of record to those that answered anything.
func (s *Scan) ask(socks [2]*net.UDPConn, addr netip.AddrPort, everyWay bool) {
	k := &knock{id: uint16(rand.Uint32())}
	var out [][]byte
	types := recordTypes[:2]
	if everyWay {
		types = recordTypes
	} else {
		m := new(dns.Msg)
		m.SetQuestion(".", dns.TypeNS) // known to every resolver, so it answers without asking anybody
		m.Id = k.id + uint16(len(recordTypes))
		if b, err := m.Pack(); err == nil {
			out = append(out, b)
		}
	}
	for i, t := range types {
		m, nonce, err := newProbe(s.secret, s.domain, t.id, smallAnswer)
		if err != nil {
			continue
		}
		m.Id = k.id + uint16(i)
		if b, err := m.Pack(); err == nil {
			k.asked = append(k.asked, question{nonce: nonce, record: i})
			out = append(out, b)
		}
	}
	sock := socks[0]
	if addr.Addr().Is6() {
		sock = socks[1]
	}
	s.mu.Lock()
	k.at, k.sent, k.alive = s.places[addr], time.Now(), everyWay
	s.waiting[addr] = k
	s.asked++
	s.mu.Unlock()
	if sock == nil {
		return
	}
	for _, b := range out {
		_, _ = sock.WriteToUDPAddrPort(b, addr)
	}
}

func (s *Scan) listen(c *net.UDPConn) {
	buf := make([]byte, 4096)
	for {
		n, from, err := c.ReadFromUDPAddrPort(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		var m dns.Msg
		if err != nil || n < 12 || m.Unpack(buf[:n]) != nil || !m.Response {
			continue
		}
		s.answered(netip.AddrPortFrom(from.Addr().Unmap(), from.Port()), &m)
	}
}

func (s *Scan) answered(from netip.AddrPort, m *dns.Msg) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := s.waiting[from]
	if k == nil || m.Id-k.id > uint16(len(recordTypes)) {
		return
	}
	k.alive = true
	i := slices.IndexFunc(k.asked, func(q question) bool { return q.record == int(m.Id-k.id) })
	if i >= 0 && checkProbe(s.secret, k.asked[i].nonce, smallAnswer, m.Answer) == nil && k.delays[k.asked[i].record] == 0 {
		k.delays[k.asked[i].record] = max(time.Since(k.sent), 1)
	}
}

// expire judges the addresses that are proven or whose time is over.
func (s *Scan) expire(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for addr, k := range s.waiting {
		late := now.Sub(k.sent) > probeTimeout
		if !late && k.delays[0] == 0 {
			continue
		}
		delete(s.waiting, addr)
		everyWay := len(k.asked) == len(recordTypes)
		record := slices.IndexFunc(k.delays[:], func(d time.Duration) bool { return d > 0 })
		if k.alive && !everyWay {
			s.progress.Alive++
			if record < 0 {
				s.again = append(s.again, addr)
				continue
			}
		}
		mark := byte(CellSilent)
		if k.alive {
			mark = CellAlive
			s.progress.Tried++
		}
		if record >= 0 {
			mark = CellReaches
			s.progress.Found++
			s.finds = append(s.finds, find{addr: addr.String(), at: k.at, record: record, delay: k.delays[record]})
		}
		delete(s.places, addr)
		s.progress.Done++
		s.mark(k.at, mark)
	}
}

func (s *Scan) mark(at uint64, as byte) {
	cell := &s.cells[int(float64(at)/float64(s.progress.Total)*float64(len(s.cells)))]
	*cell = max(*cell, as)
}

// measure asks the finalists a few times more and with large answers, and leaves out those that fail.
func (s *Scan) measure(ctx context.Context) []DNSResolver {
	p := newPool(Config{Secret: s.secret, VayDomain: s.domain}, defaultTiming)
	s.mu.Lock()
	finalists := slices.Clone(s.best(scanFinalists))
	s.progress.Measuring = true
	s.progress.ToMeasure = len(finalists) * scanRounds
	s.mu.Unlock()
	for _, f := range finalists {
		p.learn(resolver{addr: f.addr, record: recordTypes[f.record].name, delay: f.delay, size: smallAnswer, seen: time.Now()})
	}
	s.mu.Lock()
	s.judge = p
	s.mu.Unlock()
	var busy sync.WaitGroup
	for range scanRounds {
		for _, f := range finalists {
			for s.holds() && ctx.Err() == nil {
				wait(ctx, 200*time.Millisecond)
			}
			if ctx.Err() != nil {
				break
			}
			busy.Go(func() {
				if !p.rests(f.addr) {
					p.measure(ctx, f.addr)
				}
				s.mu.Lock()
				defer s.mu.Unlock()
				s.progress.Measured++
			})
			wait(ctx, 2*scanTick)
		}
		busy.Wait()
	}
	if ctx.Err() != nil {
		return nil
	}
	good := slices.DeleteFunc(p.list(), func(r DNSResolver) bool { return r.State == StateResting })
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range finalists {
		if i := slices.IndexFunc(good, func(r DNSResolver) bool { return r.Addr == f.addr }); i >= 0 && i < ScanBest {
			s.mark(f.at, CellChosen)
		}
	}
	return good
}

// rests reports whether a resolver has failed too often to be worth another look.
func (p *pool) rests(addr string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.byAddr[addr]
	return r == nil || r.state() == StateResting
}

func (s *Scan) holds() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paused
}

// SafePace lowers a pace so that the firewall of this server keeps half of its free connection table: every
// address that is asked stays in there for about 30 seconds, and a full table cuts off the users.
func SafePace(pace int) int { return safePace("/proc/sys/net/netfilter", pace) }

func safePace(dir string, pace int) int {
	read := func(name string) (int, bool) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		n, bad := strconv.Atoi(strings.TrimSpace(string(b)))
		return n, err == nil && bad == nil
	}
	room, hasLimit := read("nf_conntrack_max")
	used, hasCount := read("nf_conntrack_count")
	if !hasLimit || !hasCount {
		return pace
	}
	return max(min(pace, (room-used)/2/30), 20)
}

// list gives every resolver that has answered, best first.
func (p *pool) list() []DNSResolver {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.listLocked()
}

func (p *pool) listLocked() []DNSResolver {
	var out []DNSResolver
	for _, r := range p.byAddr {
		out = append(out, r.view())
	}
	order := []string{StateMain, StateWeak, StateResting}
	slices.SortFunc(out, func(a, b DNSResolver) int {
		return cmp.Or(
			cmp.Compare(slices.Index(order, a.State), slices.Index(order, b.State)),
			cmp.Compare(a.DelayMs, b.DelayMs), cmp.Compare(a.Addr, b.Addr),
		)
	})
	return out
}
