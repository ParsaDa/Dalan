package dalan

import (
	"bufio"
	"encoding/binary"
	"io"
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
}

// path is one connection of the session. Its records arrive in order, so the count the other end reports says
// exactly which of them did.
type path struct {
	id       uint32
	conn     io.ReadWriteCloser
	fifo     []sent
	acked    uint64
	received uint64
	pingDue  bool
	byeDue   bool
	waiting  int
	progress time.Time
	rtt      time.Duration
	bytes    int64
	stalled  bool
	retired  bool
	dead     bool
	gone     chan struct{}
}

// Session is what both ends keep of one tunnel while its connections come and go.
type Session struct {
	id         [16]byte
	onStream   func(*Stream)
	onDatagram func(flow uint32, forward uint16, p []byte)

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
	arrived  dgramWindow
	acks     map[uint32]*path
	ackNow   bool
	ackTimer bool
	inFlight int
	alone    time.Time
	closed   bool
	done     chan struct{}
}

func newSession(id [16]byte, onStream func(*Stream), onDatagram func(uint32, uint16, []byte)) *Session {
	s := &Session{
		id: id, onStream: onStream, onDatagram: onDatagram, paths: map[uint32]*path{}, streams: map[uint32]*Stream{},
		acks: map[uint32]*path{}, alone: time.Now(), done: make(chan struct{}),
	}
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
func (s *Session) Attach(id uint32, conn io.ReadWriteCloser) *path {
	p := &path{id: id, conn: conn, progress: time.Now(), pingDue: true, gone: make(chan struct{})}
	s.mu.Lock()
	if old := s.paths[id]; old != nil {
		s.drop(old)
	}
	if s.closed {
		p.dead = true
		close(p.gone)
		_ = conn.Close()
		s.mu.Unlock()
		return p
	}
	s.paths[id] = p
	s.wake.Broadcast()
	s.mu.Unlock()
	go s.send(p)
	go s.receive(p)
	return p
}

// drop forgets a path and queues what it did not deliver.
func (s *Session) drop(p *path) {
	if p.dead {
		return
	}
	p.dead = true
	close(p.gone)
	_ = p.conn.Close()
	delete(s.paths, p.id)
	delete(s.acks, p.id)
	s.resend(p)
	p.fifo = nil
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
}

func (s *Session) send(p *path) {
	var batch []byte
	for {
		s.mu.Lock()
		for {
			batch = s.next(p, batch[:0])
			if p.dead || len(batch) > 0 {
				break
			}
			s.wake.Wait()
		}
		dead := p.dead
		p.bytes += int64(len(batch))
		s.mu.Unlock()
		if dead {
			return
		}
		if _, err := p.conn.Write(batch); err != nil {
			s.lose(p)
			return
		}
	}
}

func (s *Session) lose(p *path) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop(p)
}

// next fills batch with what path p should send now: reports, then data to repeat, small packets and streams.
func (s *Session) next(p *path, batch []byte) []byte {
	if p.dead {
		return batch
	}
	now := time.Now()
	put := func(f *frame, buf []byte, asks bool) {
		if asks {
			if p.waiting == 0 {
				p.progress = now
			}
			p.waiting++
		}
		p.fifo = append(p.fifo, sent{f, now, asks})
		batch = append(batch, buf...)
	}
	if s.ackNow {
		for id, from := range s.acks { // a stalled path speaks for itself only: what it says may never arrive
			if p.stalled && from != p {
				continue
			}
			put(nil, streamRecord(recAck, id, from.received), false)
			delete(s.acks, id)
		}
		s.ackNow = len(s.acks) > 0
	}
	if p.pingDue {
		p.pingDue = false
		put(nil, seal(record(recPing, 0)), true)
	}
	if p.byeDue {
		p.byeDue = false
		put(nil, seal(record(recRetire, 0)), true)
	}
	if p.stalled || p.retired {
		return batch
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
	s.again = s.take(s.again, &batch, func(f *frame) bool { f.queued = false; give(f); return true })
	quiet := s.quiet()
	s.copies = s.take(s.copies, &batch, func(f *frame) bool {
		if f.path == p.id && s.choices() > 1 || quiet != nil && f.path != quiet.id && p != quiet {
			return false
		}
		give(f)
		return true
	})
	s.dgrams.take(p.id, s.choices() > 1, func(buf []byte) bool {
		put(nil, buf, true)
		return len(batch) < batchBytes
	})
	for len(batch) < batchBytes && s.inFlight < maxInFlight {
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
		give(f)
		if len(f.buf) <= smallChunk && len(st.out) == 0 && s.choices() > 1 {
			s.copies = append(s.copies, f)
			s.wake.Broadcast()
		}
		s.ready = append(s.ready, st)
	}
	return batch
}

// quiet is the path kept free of downloads: a lost packet of a download holds up all that follows it on the
// same connection, and small answers must not wait for that.
func (s *Session) quiet() *path {
	if s.choices() < quietFrom {
		return nil
	}
	var first *path
	for _, p := range s.paths {
		if !p.stalled && !p.retired && (first == nil || p.id < first.id) {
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
func (s *Session) take(q []*frame, batch *[]byte, offer func(*frame) bool) []*frame {
	keep := q[:0]
	for i, f := range q {
		if len(*batch) >= batchBytes {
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
		if !p.stalled && !p.retired {
			n++
		}
	}
	return n
}

func (s *Session) oweAck(p *path) {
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
		s.mu.Lock()
		p.received++
		p.bytes += int64(len(body))
		if kind != recAck { // reports of reports would never end
			s.oweAck(p)
		}
		after, ok := s.handle(p, kind, body)
		s.mu.Unlock()
		if !ok {
			s.lose(p)
			return
		}
		if after != nil {
			after()
		}
	}
}

func (s *Session) handle(p *path, kind byte, b []byte) (after func(), ok bool) {
	need := map[byte]int{recAck: 12, recOpen: 6, recData: 12, recFin: 12, recReset: 4, recWindow: 12, recDatagram: 14}[kind]
	if len(b) < need {
		return nil, false
	}
	switch kind {
	case recPing:
	case recRetire:
		s.retire(p)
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
			p.measure(now.Sub(e.at))
		}
		if e.f != nil && !e.f.acked {
			e.f.acked = true
			if e.f.buf[3] == recData {
				s.inFlight -= len(e.f.buf)
			}
		}
	}
	clear(p.fifo[:n])
	p.fifo, p.acked, p.progress = p.fifo[n:], count, now
	p.stalled = false
	s.wake.Broadcast()
	return true
}

func (p *path) measure(d time.Duration) {
	if p.rtt == 0 {
		p.rtt = d
	}
	p.rtt += (d - p.rtt) / 8
}

func (s *Session) retire(p *path) {
	if !p.retired {
		p.retired = true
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
	for _, p := range s.paths {
		p.pingDue = p.pingDue || ping
		if p.waiting == 0 {
			continue
		}
		quiet := now.Sub(p.progress)
		if !p.stalled && quiet > max(stallAfter, 4*p.rtt) {
			p.stalled = true
			s.resend(p)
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
