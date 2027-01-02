package dalan

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"math/rand/v2"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// A packet is its number, masked, then the sealed items: pieces of records, a report of arrivals, padding.
const (
	itemPiece  = 1 // record uint64, its size uint24, offset uint24, length uint16, bytes
	itemReport = 2 // newest uint64, delay in microseconds uint32, count uint8, then (skip, run) uint32 pairs

	pieceHead   = 17
	reportHead  = 14
	packetHead  = 8
	sealSize    = 16
	plainSize   = packetSize - packetHead - sealSize
	reportRuns  = 150
	keptRuns    = 512
	linkQueue   = 32 << 10
	recordsOpen = 1 << 16
	assembleFor = 10 * time.Second
	keepLost    = 3 * time.Second
)

// linkKeys seal one direction and open the other.
type linkKeys struct {
	seal, open         cipher.AEAD
	sealMask, openMask cipher.Block
}

func newLinkKeys(out, in [32]byte) linkKeys {
	made := func(k [32]byte) (cipher.AEAD, cipher.Block) { // 16 and 32 byte keys never fail
		b, _ := aes.NewCipher(k[:16])
		g, _ := cipher.NewGCM(b)
		m, _ := aes.NewCipher(k[16:])
		return g, m
	}
	var k linkKeys
	k.seal, k.sealMask = made(out)
	k.open, k.openMask = made(in)
	return k
}

func nonce(n uint64) []byte { return binary.BigEndian.AppendUint64(make([]byte, 4, 12), n) }

func (k linkKeys) pack(n uint64, plain []byte) []byte {
	b := binary.BigEndian.AppendUint64(make([]byte, 0, packetHead+len(plain)+sealSize), n)
	b = k.seal.Seal(b, nonce(n), plain, nil)
	mask(k.sealMask, b)
	return b
}

// mask hides the packet number with a pad made from the seal, so that no byte on the wire counts up.
func mask(m cipher.Block, b []byte) {
	var pad [aes.BlockSize]byte
	m.Encrypt(pad[:], b[len(b)-aes.BlockSize:])
	for i := range packetHead {
		b[i] ^= pad[i]
	}
}

func (k linkKeys) unpack(b []byte) (n uint64, plain []byte, ok bool) {
	if len(b) < packetHead+sealSize+1 {
		return 0, nil, false
	}
	var head [packetHead + aes.BlockSize]byte
	copy(head[:], b[:packetHead])
	copy(head[packetHead:], b[len(b)-aes.BlockSize:])
	mask(k.openMask, head[:])
	n = binary.BigEndian.Uint64(head[:])
	plain, err := k.open.Open(nil, nonce(n), b[packetHead:], nil)
	return n, plain, err == nil
}

// outgoing is a record for a link; without a frame it is sent once and may be lost.
type outgoing struct {
	f   *frame
	buf []byte
}

type cargo struct {
	no    uint64
	f     *frame
	buf   []byte
	parts int
}

type part struct {
	c       *cargo
	at, n   int
	arrived bool
}

type flight struct {
	departure
	parts   []*part
	settled bool // confirmed, or counted as lost
	gone    bool // confirmed
}

type run struct{ from, to uint64 }

type assembly struct {
	buf  []byte
	have map[int]struct{}
	got  int
	at   time.Time
}

// link carries records over packets that may be lost, late or doubled. Records arrive whole, in any order.
type link struct {
	keys    linkKeys
	send    func([]byte)
	deliver func(kind byte, body []byte)
	acked   func([]*frame)
	wake    chan struct{}
	// hear learns where the packets of this link come from; nil when nobody asks.
	hear func(netip.AddrPort, int)

	mu     sync.Mutex
	room   *sync.Cond
	closed bool

	rate     rate
	nextNo   uint64
	nextPack uint64
	queue    []*part
	queued   int
	lost     []*part
	flights  []flight
	firstPk  uint64
	newestAt time.Time
	nextSend time.Time
	lookAt   time.Time
	settled  int // the first so many flights are settled

	runs     []run // packets that arrived, newest first
	below    uint64
	newest   time.Time
	unseen   int
	reportAt time.Time

	partial map[uint64]*assembly
	whole   seenWindow
	swept   time.Time
}

func newLink(keys linkKeys, rtt time.Duration, send func([]byte), deliver func(byte, []byte), acked func([]*frame)) *link {
	l := &link{keys: keys, send: send, deliver: deliver, acked: acked, wake: make(chan struct{}, 1), partial: map[uint64]*assembly{}}
	l.whole.bits = make([]uint64, recordsOpen/64)
	l.rate.srtt, l.rate.rttvar = rtt, rtt/2
	l.nextPack, l.nextNo, l.firstPk = 1, 1, 1
	l.room = sync.NewCond(&l.mu)
	go l.run()
	return l
}

// atMost caps the speed; 0 is no cap.
func (l *link) atMost(bytesPerSecond float64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.rate.limit = bytesPerSecond
}

func (l *link) poke() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// Write hands records to the link and waits while it holds more than it can send soon.
func (l *link) Write(recs []outgoing) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range recs {
		c := &cargo{no: l.nextNo, f: r.f, buf: r.buf}
		l.nextNo++
		for at := 0; at < len(r.buf); {
			n := min(len(r.buf)-at, plainSize-pieceHead)
			l.queue = append(l.queue, &part{c: c, at: at, n: n})
			c.parts++
			at += n
		}
		l.queued += len(r.buf)
	}
	l.poke()
	for l.queued > linkQueue && !l.closed {
		l.room.Wait()
	}
	if l.closed {
		return errClosed
	}
	return nil
}

// Close stops the link.
func (l *link) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	l.room.Broadcast()
	l.poke()
	return nil
}

// forget gives up all that is under way; the session sends it elsewhere.
func (l *link) forget() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.queue, l.lost, l.queued = nil, nil, 0
	for i := range l.flights {
		if f := &l.flights[i]; !f.settled {
			f.settled = true
			l.rate.lose(f.size)
		}
		l.flights[i].parts = nil
	}
	l.room.Broadcast()
}

func (l *link) run() {
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		l.mu.Lock()
		if l.closed {
			l.mu.Unlock()
			return
		}
		plain, n, wait := l.compose(time.Now())
		l.mu.Unlock()
		if plain != nil {
			l.send(l.keys.pack(n, plain))
			continue
		}
		timer.Reset(wait)
		select {
		case <-timer.C:
		case <-l.wake:
		}
	}
}

// compose makes the next packet, or says how long nothing has to be sent.
func (l *link) compose(now time.Time) (plain []byte, n uint64, wait time.Duration) {
	if !now.Before(l.lookAt) {
		l.lookAt = now.Add(max(l.findLost(now), time.Millisecond))
	}
	wait = l.lookAt.Sub(now)
	l.sweep(now)
	ready := len(l.lost)+len(l.queue) > 0
	if !ready {
		l.rate.idle()
	}
	open := ready && l.rate.inFlight < l.rate.window(now)
	if open {
		if d := l.nextSend.Sub(now); d > 0 {
			open, wait = false, min(wait, d)
		}
	}
	due := l.unseen > 0 && !now.Before(l.reportAt)
	if !open && !due {
		if l.unseen > 0 {
			wait = min(wait, l.reportAt.Sub(now))
		}
		return nil, 0, max(wait, 50*time.Microsecond)
	}
	plain = make([]byte, 0, plainSize)
	var parts []*part
	if due { // a report travels alone: a full piece leaves no room for it
		plain = l.report(plain, now)
	} else {
		plain, parts = l.load(plain)
	}
	plain = pad(plain)
	n = l.nextPack
	l.nextPack++
	f := flight{parts: parts, settled: len(parts) == 0}
	if len(parts) > 0 {
		size := len(plain) + packetHead + sealSize
		f.departure = l.rate.depart(now, size)
		if at := now.Add(l.rate.silence()); at.Before(l.lookAt) {
			l.lookAt = at
		}
		l.nextSend = later(l.nextSend, now.Add(-burstAhead)).Add(time.Duration(float64(size) / l.rate.pace() * float64(time.Second)))
	}
	l.flights = append(l.flights, f)
	return plain, n, 0
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// pad gives short packets a length that says nothing about what is in them.
func pad(b []byte) []byte {
	room := plainSize - len(b)
	if room <= 0 {
		return b
	}
	return append(b, make([]byte, 1+rand.IntN(min(room, 96)))...)
}

func (l *link) load(b []byte) ([]byte, []*part) {
	var parts []*part
	for _, q := range []*[]*part{&l.lost, &l.queue} {
		for len(*q) > 0 {
			p := (*q)[0]
			if !p.arrived && len(b)+pieceHead+p.n > plainSize {
				return b, parts
			}
			(*q)[0] = nil
			*q = (*q)[1:]
			if q == &l.queue {
				l.queued -= p.n
				l.room.Broadcast()
			}
			if p.arrived {
				continue
			}
			b = append(b, itemPiece)
			b = binary.BigEndian.AppendUint64(b, p.c.no)
			b = append(b, byte(len(p.c.buf)>>16), byte(len(p.c.buf)>>8), byte(len(p.c.buf)), byte(p.at>>16), byte(p.at>>8), byte(p.at))
			b = binary.BigEndian.AppendUint16(b, uint16(p.n))
			b = append(b, p.c.buf[p.at:p.at+p.n]...)
			parts = append(parts, p)
		}
	}
	return b, parts
}

// findLost queues what should have been confirmed by now and says when to look again.
func (l *link) findLost(now time.Time) time.Duration {
	r := &l.rate
	late := r.srtt + max(r.srtt/4, 2*r.rttvar, 4*time.Millisecond)
	silent := r.silence()
	next := time.Second
	drop := 0
	for drop < l.settled {
		if f := &l.flights[drop]; !f.gone && !f.at.IsZero() && now.Sub(f.at) <= keepLost {
			break
		}
		drop++
	}
	for i := l.settled; i < len(l.flights); i++ {
		f := &l.flights[i]
		if f.settled {
			if i == l.settled {
				l.settled++
			}
			continue
		}
		limit := silent
		if f.at.Before(l.newestAt) { // something sent later has arrived
			limit = late
		}
		if age := now.Sub(f.at); age < limit {
			next = min(next, limit-age)
			if limit == silent {
				break // the rest were sent later still
			}
			continue
		}
		f.settled = true
		r.lose(f.size)
		for _, p := range f.parts {
			if p.c.f != nil && !p.arrived {
				l.lost = append(l.lost, p)
			}
		}
	}
	clear(l.flights[:drop])
	l.flights = l.flights[drop:]
	l.settled -= drop
	l.firstPk += uint64(drop)
	return next
}

// Receive takes a packet from the wire; false means that it was not sealed for this link.
func (l *link) Receive(b []byte) bool {
	n, plain, ok := l.keys.unpack(b)
	if !ok {
		return false
	}
	now := time.Now()
	var whole [][]byte
	var done []*frame
	l.mu.Lock()
	if l.closed || !l.arrived(n) {
		l.mu.Unlock()
		return true
	}
	for len(plain) > 0 && plain[0] != 0 {
		var used int
		switch plain[0] {
		case itemPiece:
			var rec []byte
			if rec, used = l.assemble(plain, now); rec != nil {
				whole = append(whole, rec)
			}
			l.owe(now)
		case itemReport:
			var got []*frame
			got, used = l.confirmed(plain, now)
			done = append(done, got...)
		}
		if used == 0 {
			break
		}
		plain = plain[used:]
	}
	l.mu.Unlock()
	if len(done) > 0 {
		l.acked(done)
	}
	for _, rec := range whole {
		l.deliver(rec[3], rec[recHead:])
	}
	return true
}

func (l *link) owe(now time.Time) {
	if l.unseen++; l.unseen == 1 {
		l.reportAt = now.Add(ackDelay)
		l.poke()
	}
}

// arrived notes a packet number; false means it came before.
func (l *link) arrived(n uint64) bool {
	if n < l.below {
		return false
	}
	i := 0
	for i < len(l.runs) && l.runs[i].from > n {
		i++
	}
	if i < len(l.runs) && n <= l.runs[i].to {
		return false
	}
	if i == 0 {
		l.newest = time.Now()
	}
	joinsNewer := i > 0 && l.runs[i-1].from == n+1
	joinsOlder := i < len(l.runs) && l.runs[i].to == n-1
	switch {
	case joinsNewer && joinsOlder:
		l.runs[i-1].from = l.runs[i].from
		l.runs = slices.Delete(l.runs, i, i+1)
	case joinsNewer:
		l.runs[i-1].from = n
	case joinsOlder:
		l.runs[i].to = n
	default:
		l.runs = slices.Insert(l.runs, i, run{n, n})
	}
	if len(l.runs) > keptRuns {
		l.below = l.runs[keptRuns].to + 1
		l.runs = l.runs[:keptRuns]
	}
	return true
}

func (l *link) report(b []byte, now time.Time) []byte {
	l.unseen = 0
	if len(l.runs) == 0 {
		return b
	}
	k := min(len(l.runs), reportRuns)
	b = append(b, itemReport)
	b = binary.BigEndian.AppendUint64(b, l.runs[0].to)
	b = binary.BigEndian.AppendUint32(b, uint32(now.Sub(l.newest).Microseconds()))
	b = append(b, byte(k))
	next := l.runs[0].to
	for _, r := range l.runs[:k] {
		b = binary.BigEndian.AppendUint32(b, uint32(next-r.to))
		b = binary.BigEndian.AppendUint32(b, uint32(r.to-r.from))
		next = r.from
	}
	return b
}

func (l *link) confirmed(b []byte, now time.Time) (done []*frame, used int) {
	if len(b) < reportHead {
		return nil, 0
	}
	to := binary.BigEndian.Uint64(b[1:])
	delay := time.Duration(binary.BigEndian.Uint32(b[9:])) * time.Microsecond
	used = reportHead + 8*int(b[13])
	if len(b) < used {
		return nil, 0
	}
	var newest departure
	bytes, inFlight := 0, 0
	for i := reportHead; i < used; i += 8 {
		to -= uint64(binary.BigEndian.Uint32(b[i:]))
		from := to - uint64(binary.BigEndian.Uint32(b[i+4:]))
		if from > to || to >= l.nextPack {
			return done, 0
		}
		for n := max(from, l.firstPk); n <= to; n++ {
			f := &l.flights[n-l.firstPk]
			if f.gone || f.size == 0 {
				continue
			}
			bytes += f.size
			if !f.settled {
				inFlight += f.size
			}
			f.gone, f.settled = true, true
			if f.at.After(newest.at) {
				newest = f.departure
			}
			for _, p := range f.parts {
				if p.arrived {
					continue
				}
				p.arrived = true
				if p.c.parts--; p.c.parts == 0 && p.c.f != nil {
					done = append(done, p.c.f)
				}
			}
			f.parts = nil
		}
		to = from
	}
	if bytes > 0 {
		l.newestAt = later(l.newestAt, newest.at)
		l.lookAt = later(now, l.lookAt.Add(-time.Second))
		l.rate.arrive(now, newest, bytes, inFlight, delay)
		l.poke()
	}
	return done, used
}

func (l *link) assemble(b []byte, now time.Time) (rec []byte, used int) {
	if len(b) < pieceHead {
		return nil, 0
	}
	no := binary.BigEndian.Uint64(b[1:])
	size := int(b[9])<<16 | int(b[10])<<8 | int(b[11])
	at := int(b[12])<<16 | int(b[13])<<8 | int(b[14])
	n := int(binary.BigEndian.Uint16(b[15:]))
	used = pieceHead + n
	if len(b) < used || at+n > size || size > maxRecord+recHead || size < recHead {
		return nil, 0
	}
	if l.whole.has(no) {
		return nil, used
	}
	a := l.partial[no]
	if a == nil {
		a = &assembly{buf: make([]byte, size), have: map[int]struct{}{}}
		l.partial[no] = a
	}
	a.at = now
	if _, twice := a.have[at]; twice || len(a.buf) != size {
		return nil, used
	}
	a.have[at] = struct{}{}
	copy(a.buf[at:], b[pieceHead:used])
	if a.got += n; a.got < size {
		return nil, used
	}
	delete(l.partial, no)
	l.whole.first(no)
	return a.buf, used
}

func (l *link) sweep(now time.Time) {
	if now.Sub(l.swept) < time.Second {
		return
	}
	l.swept = now
	for no, a := range l.partial {
		if now.Sub(a.at) > assembleFor {
			delete(l.partial, no)
		}
	}
}
