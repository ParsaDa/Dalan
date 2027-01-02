package dalan

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"math/rand/v2"
	"slices"
	"sync"
	"time"
)

const (
	batchBytes = 64 << 10
	// maxInFlight bounds the memory held for data the other end has not confirmed.
	maxInFlight = 128 << 20
	ackDelay    = 5 * time.Millisecond
	tick        = 100 * time.Millisecond
	pingEvery   = 2 * time.Second
	// A path without progress for stallAfter, or four round trips, gets no more data; after deadAfter it is closed.
	stallAfter = 800 * time.Millisecond
	deadAfter  = 8 * time.Second
	// grace is how long users' connections wait for a path when none is left.
	grace = 60 * time.Second
	// smallChunk is the largest piece of data that is sent over two paths.
	smallChunk = 1000
	// youngStream is how much a stream may have written and still count as a click, not a download.
	youngStream = 64 << 10
	// quietFrom is how many usable paths there must be before one is kept free of downloads.
	quietFrom = 3
)

// frame is a record that has to arrive; it is sent again until some path delivered it.
type frame struct {
	buf    []byte
	acked  bool
	queued bool
	path   uint32
}

type sent struct {
	f    *frame
	at   time.Time
	asks bool // the other end reports the arrival of this record
	size int
}

// path is one connection of the session. Its records arrive in order, so the count the other end reports says
// exactly which of them did.
type path struct {
	id       uint32
	rank     int
	link     *link
	out      map[*frame]time.Time
	trial    bool
	tested   int
	testDue  int
	conn     io.ReadWriteCloser
	fifo     []sent
	acked    uint64
	received uint64
	pingDue  bool
	byeDue   bool
	waiting  int
	progress time.Time
	rtt      time.Duration
	least    time.Duration // the shortest round trip seen
	bytes    int64
	done     int64 // bytes that arrived, both directions
	opened   time.Time
	part     float64 // of the limit that this path uses up, so that the size is no mark
	speed    speed
	worn     bool
	full     bool // reached the limit and takes nothing while others can
	freed    bool // may pass the limit, as a probe or since nothing could take its place
	left     bool // what it still held was given to others
	stalled  bool
	retired  bool
	dead     bool
	gone     chan struct{}
	// probe marks a path that only tests its way: tests sent, those that arrived, and those of the other end.
	probe                    bool
	testsSent, proved, heard int
}

// Session is what both ends keep of one tunnel while its connections come and go.
type Session struct {
	id         [16]byte
	born       time.Time
	onStream   func(*Stream)
	onDatagram func(flow uint32, forward uint16, p []byte)
	onTest     func(testMessage)

	mu       sync.Mutex
	wake     *sync.Cond
	paths    map[uint32]*path
	streams  map[uint32]*Stream
	seen     idSet
	nextID   uint32
	ready    []*Stream
	control  []*frame
	again    []*frame
	copies   []*frame
	dgrams   dgramQueue
	arrived  seenWindow
	acks     map[uint32]*path
	ackNow   bool
	ackTimer bool
	inFlight int
	hold     hold
	alone    time.Time
	level    int
	// peerLevel is the rank the other end sends over, as its pings say.
	peerLevel int
	// pings numbers the pings sent; peerPings is the newest one that came.
	pings, peerPings uint32
	// peerTests is true when the other end can test its ways.
	peerTests bool
	used      [2]used
	switched  *DalanSwitch
	trust     [ranks]trust
	// smart learns the limit of the line; dials is true at the end that opens the connections.
	smart, dials bool
	learner      learner
	peerLimitKB  int64
	stuck        int // ticks without a path that takes data
	closed       bool
	done         chan struct{}
}

func newSession(id [16]byte, onStream func(*Stream), onDatagram func(uint32, uint16, []byte)) *Session {
	s := &Session{
		id: id, born: time.Now(), onStream: onStream, onDatagram: onDatagram, paths: map[uint32]*path{}, streams: map[uint32]*Stream{},
		acks: map[uint32]*path{}, alone: time.Now(), level: ranks, peerLevel: ranks, used: [2]used{{ranks, ranks}, {ranks, ranks}}, done: make(chan struct{}),
	}
	s.arrived.bits = make([]uint64, dgramRemembered/64)
	s.wake = sync.NewCond(&s.mu)
	go s.watch()
	return s
}

// Done is closed when the session ended and its streams with it.
func (s *Session) Done() <-chan struct{} { return s.done }

// Close ends the session, its paths and its streams.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.done)
	for _, p := range s.paths {
		s.drop(p)
	}
	for _, st := range s.streams {
		st.fail(errClosed)
	}
	s.wake.Broadcast()
}

// Attach gives the session one more connection to use. The path's gone channel closes when it is lost.
func (s *Session) Attach(id uint32, rank int, conn io.ReadWriteCloser) *path {
	return s.join(hello{Path: id}, rank, conn)
}

func (s *Session) join(h hello, rank int, conn io.ReadWriteCloser) *path {
	p := newPath(h.Path, rank)
	p.probe = h.Probe
	p.conn = conn
	if s.attach(p) {
		go s.send(p)
		go s.receive(p)
	}
	return p
}

// AttachLink is Attach for a path of packets. Its records come through deliver, its arrivals through acked.
func (s *Session) AttachLink(id uint32, rank int, build func(deliver func(byte, []byte), acked func([]*frame)) *link) *path {
	return s.joinLink(hello{Path: id}, rank, build)
}

func (s *Session) joinLink(h hello, rank int, build func(deliver func(byte, []byte), acked func([]*frame)) *link) *path {
	p := newPath(h.Path, rank)
	p.probe = h.Probe
	p.out = map[*frame]time.Time{}
	p.link = build(func(kind byte, body []byte) { s.arrive(p, kind, body) }, func(done []*frame) { s.delivered(p, done) })
	p.conn = linkCloser{p.link}
	if s.attach(p) {
		go s.send(p)
	}
	return p
}

type linkCloser struct{ *link }

func (linkCloser) Read([]byte) (int, error)  { return 0, io.EOF }
func (linkCloser) Write([]byte) (int, error) { return 0, errClosed }

func newPath(id uint32, rank int) *path {
	now := time.Now()
	return &path{id: id, rank: rank, progress: now, opened: now, part: 0.5 + 0.2*rand.Float64(), pingDue: true, gone: make(chan struct{})}
}

func (s *Session) attach(p *path) bool {
	id, conn := p.id, p.conn
	s.mu.Lock()
	if old := s.paths[id]; old != nil {
		s.drop(old)
	}
	if s.closed {
		p.dead = true
		close(p.gone)
		_ = conn.Close()
		s.mu.Unlock()
		return false
	}
	p.trial = s.trust[p.rank].need > 0
	s.paths[id] = p
	s.relevel()
	s.wake.Broadcast()
	s.mu.Unlock()
	return true
}

// drop forgets a path and queues what it did not deliver.
func (s *Session) drop(p *path) {
	if p.dead {
		return
	}
	broke := !p.stalled && !p.retired
	p.dead = true
	close(p.gone)
	_ = p.conn.Close()
	delete(s.paths, p.id)
	delete(s.acks, p.id)
	s.resend(p)
	p.fifo = nil
	if broke {
		s.troubled(p, time.Now())
		s.failed(p)
	}
	s.learner.ended(p)
	s.relevel()
	if len(s.paths) == 0 {
		s.alone = time.Now()
	}
	s.reportAgain()
	s.wake.Broadcast()
}

// reportAgain repeats what arrived on every path, since a report may have been lost with the one that failed.
func (s *Session) reportAgain() {
	for _, p := range s.paths {
		s.oweAck(p)
	}
}

func (s *Session) resend(p *path) {
	for _, e := range p.fifo {
		if e.f != nil && !e.f.acked && !e.f.queued {
			e.f.queued = true
			s.again = append(s.again, e.f)
		}
	}
	if p.link == nil {
		return
	}
	for f := range p.out {
		if repeats(f.buf[3]) && !f.acked && !f.queued {
			f.queued = true
			s.again = append(s.again, f)
		}
	}
	clear(p.out)
	p.waiting = 0
	p.link.forget()
}

// repeats tells records of the session from those that speak of one path or one moment only.
func repeats(kind byte) bool {
	return kind == recOpen || kind == recData || kind == recFin || kind == recReset || kind == recWindow || kind == recWorn || kind == recTest
}

func (s *Session) send(p *path) {
	var batch []byte
	var recs []outgoing
	for {
		s.mu.Lock()
		if v := &p.speed; !v.start.IsZero() {
			v.spent, v.start = v.spent+time.Since(v.start), time.Time{}
		}
		for {
			batch, recs = s.next(p, batch[:0], recs[:0])
			if p.dead || len(batch)+len(recs) > 0 {
				break
			}
			s.wake.Wait()
		}
		dead := p.dead
		p.bytes += int64(len(batch))
		p.speed.start = time.Now()
		s.fill(p)
		s.mu.Unlock()
		if dead {
			return
		}
		var err error
		if p.link != nil {
			err = p.link.Write(recs)
		} else {
			_, err = p.conn.Write(batch)
		}
		clear(recs)
		if err != nil {
			s.lose(p)
			return
		}
	}
}

// pingRecord tells the other end over which rank this one sends, what limit it follows and whether path p may pass it.
func (s *Session) pingRecord(p *path, size int) []byte {
	b := append(record(recPing, size), make([]byte, size)...)
	b[recHead] = wireRanks[s.level]
	binary.BigEndian.PutUint32(b[recHead+1:], uint32(s.limitKB()))
	if s.learner.probe == p {
		b[recHead+5] = 1
	}
	s.pings++
	binary.BigEndian.PutUint32(b[recHead+6:], s.pings)
	b[recHead+leastPing] = 1
	return seal(b)
}

// troubled notes a connection that broke or fell silent, which a filter does after so many bytes.
func (s *Session) troubled(p *path, now time.Time) {
	if s.smart && s.dials && p.link == nil && !p.probe && !p.worn && !p.retired {
		s.learner.trouble(p.done, p.opened, now)
	}
}

func (s *Session) lose(p *path) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop(p)
}

// next gives what path p should send now: reports, then data to repeat, small packets and streams. A link
// takes them as records, a connection as one batch.
func (s *Session) next(p *path, batch []byte, recs []outgoing) ([]byte, []outgoing) {
	if p.dead {
		return batch, recs
	}
	now, size := time.Now(), 0
	put := func(f *frame, buf []byte, asks bool) {
		size += len(buf)
		if p.link != nil && buf[3] != recDatagram {
			if f == nil {
				f = &frame{buf: buf}
			}
			if _, again := p.out[f]; again {
				return
			}
			if p.waiting == 0 && !p.stalled {
				p.progress = now
			}
			p.out[f] = now
			p.waiting = len(p.out)
		}
		if p.link != nil {
			recs = append(recs, outgoing{f, buf})
			return
		}
		if asks {
			if p.waiting == 0 {
				p.progress = now
			}
			p.waiting++
		}
		p.fifo = append(p.fifo, sent{f, now, asks, len(buf)})
		batch = append(batch, buf...)
	}
	if s.ackNow {
		for id, from := range s.acks { // a path that lost its speed speaks for itself only: others would wait on it
			if (p.stalled || p.worn || p.left || p.probe) && from != p {
				continue
			}
			put(nil, streamRecord(recAck, id, from.received), false)
			delete(s.acks, id)
		}
		s.ackNow = len(s.acks) > 0
	}
	if p.pingDue {
		p.pingDue = false
		put(nil, s.pingRecord(p, pingSize), true)
	}
	if p.byeDue {
		p.byeDue = false
		put(nil, seal(record(recRetire, 0)), true)
	}
	for ; p.testDue > 0; p.testDue-- {
		p.testsSent++
		put(nil, s.pingRecord(p, testSize), true)
	}
	if p.stalled || p.retired || !s.carries(p) {
		return batch, recs
	}
	give := func(f *frame) {
		f.path = p.id
		put(f, f.buf, true)
	}
	for _, f := range s.control {
		give(f)
		if s.choices() > 1 {
			s.copies = append(s.copies, f)
		}
	}
	clear(s.control)
	s.control = s.control[:0]
	s.again = s.take(s.again, &size, func(f *frame) bool { f.queued = false; give(f); return true })
	quiet := s.quiet()
	s.copies = s.take(s.copies, &size, func(f *frame) bool {
		if f.path == p.id && s.choices() > 1 || quiet != nil && f.path != quiet.id && p != quiet {
			return false
		}
		give(f)
		return true
	})
	s.dgrams.take(p.id, s.choices() > 1, func(buf []byte) bool {
		put(nil, buf, true)
		return size < batchBytes
	})
	full := batchBytes
	if p.link != nil {
		full = linkQueue
	}
	for size < full && s.inFlight < maxInFlight {
		if p != quiet && s.hold.limit > 0 && s.inFlight >= s.hold.limit && p.link == nil { // a link paces itself
			break
		}
		st := s.pick(p == quiet)
		if st == nil {
			break
		}
		f := st.pull()
		if f == nil {
			st.queued = false
			continue
		}
		s.inFlight += len(f.buf)
		s.hold.most = max(s.hold.most, s.inFlight)
		give(f)
		if len(f.buf) <= smallChunk && len(st.out) == 0 && s.choices() > 1 {
			s.copies = append(s.copies, f)
			s.wake.Broadcast()
		}
		s.ready = append(s.ready, st)
	}
	return batch, recs
}

// quiet is the path kept free of downloads: a lost packet of a download holds up all that follows it on the
// same connection, and small answers must not wait for that.
func (s *Session) quiet() *path {
	if s.choices() < quietFrom {
		return nil
	}
	var first *path
	for _, p := range s.paths {
		if s.carries(p) && p.link == nil && !p.freed && (first == nil || p.id < first.id) {
			first = p
		}
	}
	return first
}

// pick takes the next stream with something to send, for the quiet path only one that is small.
func (s *Session) pick(small bool) *Stream {
	for i, st := range s.ready {
		if small && st.unsent > smallChunk && st.wrote > youngStream {
			continue
		}
		s.ready = slices.Delete(s.ready, i, i+1)
		return st
	}
	return nil
}

// take offers the frames of a queue until the batch is full and returns those that stay.
func (s *Session) take(q []*frame, size *int, offer func(*frame) bool) []*frame {
	keep := q[:0]
	for i, f := range q {
		if *size >= batchBytes {
			keep = append(keep, q[i:]...)
			break
		}
		if !f.acked && !offer(f) {
			keep = append(keep, f)
		}
	}
	clear(q[len(keep):])
	return keep
}

// choices counts the paths that take data now.
func (s *Session) choices() int {
	n := 0
	for _, p := range s.paths {
		if s.carries(p) {
			n++
		}
	}
	return n
}

func (s *Session) oweAck(p *path) {
	if p.link != nil { // a link reports for itself
		return
	}
	s.acks[p.id] = p
	if s.ackTimer {
		return
	}
	s.ackTimer = true
	time.AfterFunc(ackDelay, func() {
		s.mu.Lock()
		s.ackTimer = false
		s.ackNow = len(s.acks) > 0
		s.mu.Unlock()
		s.wake.Broadcast()
	})
}

func (s *Session) receive(p *path) {
	r := bufio.NewReaderSize(p.conn, batchBytes)
	for {
		kind, body, err := readRecord(r)
		if err != nil {
			s.lose(p)
			return
		}
		if !s.arrive(p, kind, body) {
			return
		}
	}
}

func (s *Session) arrive(p *path, kind byte, body []byte) bool {
	s.mu.Lock()
	p.received++
	p.bytes += int64(len(body))
	p.done += int64(len(body))
	if kind != recAck && p.link == nil { // reports of reports would never end
		s.oweAck(p)
	}
	after, ok := s.handle(p, kind, body)
	s.mu.Unlock()
	if !ok {
		s.lose(p)
		return false
	}
	if after != nil {
		after()
	}
	return true
}

func (s *Session) handle(p *path, kind byte, b []byte) (after func(), ok bool) {
	need := map[byte]int{recPing: leastPing, recAck: 12, recOpen: 6, recData: 12, recFin: 12, recReset: 4, recWindow: 12, recDatagram: 14, recWorn: 12}[kind]
	if len(b) < need {
		return nil, false
	}
	switch kind {
	case recPing:
		s.peerTests = s.peerTests || len(b) > leastPing && b[leastPing] == 1
		if len(b) >= testSize {
			p.heard++
		}
		// Pings take different paths, so one that comes late says what is no longer true.
		if n := binary.BigEndian.Uint32(b[6:]); int32(n-s.peerPings) > 0 {
			s.peerPings = n
			if level := slices.Index(wireRanks[:], b[0]); level >= 0 {
				s.peerLevel = level
				s.moved(false, s.peerLevel)
			}
			if !s.dials {
				s.peerLimitKB = int64(binary.BigEndian.Uint32(b[1:]))
			}
		}
		if !s.dials {
			p.freed = p.freed || b[5] == 1
			p.full = p.full && !p.freed
		}
	case recTest:
		var m testMessage
		if json.Unmarshal(b, &m) != nil {
			return nil, false
		}
		if s.onTest != nil {
			return func() { s.onTest(m) }, true
		}
	case recRetire:
		s.retire(p)
	case recWorn:
		if from := s.paths[binary.BigEndian.Uint32(b)]; from != nil && s.dials {
			s.wear(from, int64(binary.BigEndian.Uint64(b[4:])), time.Now())
		}
	case recAck:
		if from := s.paths[binary.BigEndian.Uint32(b)]; from != nil {
			return nil, s.confirm(from, binary.BigEndian.Uint64(b[4:]))
		}
	case recDatagram:
		if s.onDatagram != nil && s.arrived.first(binary.BigEndian.Uint64(b)) {
			flow, forward := binary.BigEndian.Uint32(b[8:]), binary.BigEndian.Uint16(b[12:])
			return func() { s.onDatagram(flow, forward, b[14:]) }, true
		}
	case recOpen, recData, recFin, recReset, recWindow:
		st := s.stream(binary.BigEndian.Uint32(b))
		if st == nil {
			return nil, true
		}
		return st.handle(kind, b[4:]), true
	default:
		return nil, false
	}
	return nil, true
}

// stream finds a stream or, at the end that does not open them, makes the one a first record speaks of.
func (s *Session) stream(id uint32) *Stream {
	if st := s.streams[id]; st != nil || s.onStream == nil {
		return st
	}
	if s.closed || !s.seen.add(id) {
		return nil
	}
	return s.newStream(id)
}

func (s *Session) confirm(p *path, count uint64) bool {
	n := count - p.acked
	if count < p.acked {
		return true
	}
	if n > uint64(len(p.fifo)) {
		return false
	}
	if n == 0 {
		return true
	}
	now := time.Now()
	for _, e := range p.fifo[:n] {
		if e.asks {
			p.waiting--
			p.tested++
			if e.size >= testSize {
				p.proved++
			}
			p.measure(now.Sub(e.at))
			if s.carries(p) {
				s.hold.sample(now.Sub(e.at))
				s.hold.arrived += e.size
			}
		}
		p.done += int64(e.size)
		s.settle(e.f)
	}
	clear(p.fifo[:n])
	p.fifo, p.acked = p.fifo[n:], count
	s.works(p, now)
	return true
}

func (s *Session) settle(f *frame) {
	if f != nil && !f.acked {
		f.acked = true
		if f.buf[3] == recData {
			s.inFlight -= len(f.buf)
		}
	}
}

// delivered is confirm for a link, which knows each record that arrived.
func (s *Session) delivered(p *path, done []*frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for _, f := range done {
		if at, ok := p.out[f]; ok {
			p.measure(now.Sub(at))
			p.tested++
			if len(f.buf) >= testSize {
				p.proved++
			}
			delete(p.out, f)
		}
		s.settle(f)
	}
	p.waiting = len(p.out)
	s.works(p, now)
}

// works notes that data arrived over a path; one on trial is trusted after enough of it.
func (s *Session) works(p *path, now time.Time) {
	p.progress, p.stalled = now, false
	if p.trial && p.tested >= s.trust[p.rank].need {
		p.trial = false
	}
	s.relevel()
	s.wake.Broadcast()
}

func (p *path) measure(d time.Duration) {
	if p.rtt == 0 {
		p.rtt, p.least = d, d
	}
	p.rtt += (d - p.rtt) / 8
	p.least = min(p.least, d)
}

func (s *Session) retire(p *path) {
	if !p.retired {
		p.retired = true
		if p.worn && !p.left { // what waits on it would hold up everything behind
			p.left = true
			s.resend(p)
		}
		s.wake.Broadcast()
	}
}

// Retire stops giving a path new data at both ends and closes it once what it carries has arrived.
func (s *Session) Retire(p *path) {
	s.mu.Lock()
	if p.dead || p.retired {
		s.mu.Unlock()
		return
	}
	s.retire(p)
	p.byeDue = true
	s.mu.Unlock()
	s.wake.Broadcast()
	go func() {
		for range 20 {
			time.Sleep(500 * time.Millisecond)
			s.mu.Lock()
			empty := p.waiting == 0 && !p.byeDue
			s.mu.Unlock()
			if empty {
				break
			}
		}
		time.Sleep(time.Second)
		s.lose(p)
	}()
}

func (s *Session) watch() {
	t := time.NewTicker(tick)
	defer t.Stop()
	for n := 0; ; n++ {
		select {
		case <-s.done:
			return
		case now := <-t.C:
			if !s.check(now, n%int(pingEvery/tick) == 0) {
				s.Close()
				return
			}
		}
	}
}

func (s *Session) check(now time.Time, ping bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.paths) == 0 {
		return now.Sub(s.alone) < grace
	}
	s.unfill()
	s.hold.step(now)
	for _, p := range s.paths {
		p.pingDue = p.pingDue || ping
		if p.link == nil && p.retired && !p.left && p.late(lateAfter, now) { // it went past the limit before it was let go
			p.left = true
			s.resend(p)
		}
		if p.link == nil && p.passes() && (s.smart && p.speed.slowed(p.done, p.late(lateAfter, now), now) || s.behind(p, now)) {
			s.wear(p, p.speed.good, now)
		}
		switch {
		case p.stalled:
		case p.probe:
			p.testDue = min(testsPerTick, probeTests-p.testsSent)
		case p.trial:
			p.testDue = min(testsPerTick, s.trust[p.rank].need)
		}
		if p.waiting == 0 && !p.stalled {
			continue
		}
		quiet := now.Sub(p.progress)
		if !p.stalled && quiet > max(stallAfter, 4*p.rtt) {
			p.stalled, p.tested = true, 0
			s.troubled(p, now)
			s.resend(p)
			s.failed(p)
			s.relevel()
			s.reportAgain()
		}
		if quiet > deadAfter {
			s.drop(p)
		}
	}
	s.wake.Broadcast()
	return true
}

func (s *Session) streamCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.streams)
}

// idSet remembers which stream numbers were used; they come nearly in order.
type idSet struct {
	below uint32
	more  map[uint32]struct{}
}

func (i *idSet) add(id uint32) bool {
	if _, ok := i.more[id]; ok || id < i.below {
		return false
	}
	if i.more == nil {
		i.more = map[uint32]struct{}{}
	}
	i.more[id] = struct{}{}
	for {
		if _, ok := i.more[i.below]; !ok {
			return true
		}
		delete(i.more, i.below)
		i.below++
	}
}
