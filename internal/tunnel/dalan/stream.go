package dalan

import (
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"sync"
	"time"
)

const (
	firstWindow = 1 << 20
	lastWindow  = 16 << 20
	sendBuffer  = 512 << 10
)

var (
	errReset  = errors.New("the other end closed the connection")
	errClosed = errors.New("the tunnel is closed")
)

type piece struct {
	at uint64
	b  []byte
}

// Stream is one user connection inside the session. Its data carries offsets, so it may arrive in any order,
// and twice.
type Stream struct {
	Forward uint16

	id   uint32
	s    *Session
	cond *sync.Cond
	err  error

	out      []*frame
	unsent   int
	wrote    uint64
	limit    uint64
	finished bool
	queued   bool

	opened   bool
	in       []piece
	read     uint64
	end      uint64
	hasEnd   bool
	window   uint64
	promised uint64
	grew     time.Time
	readDone bool
}

func (s *Session) newStream(id uint32) *Stream {
	st := &Stream{id: id, s: s, limit: firstWindow, window: firstWindow, promised: firstWindow, grew: time.Now()}
	st.cond = sync.NewCond(&s.mu)
	s.streams[id] = st
	return st
}

// Open starts a stream to a forward of the other end.
func (s *Session) Open(forward uint16) (*Stream, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errClosed
	}
	st := s.newStream(s.nextID)
	s.nextID++
	st.Forward, st.opened = forward, true
	b := binary.BigEndian.AppendUint32(record(recOpen, 6), st.id)
	st.tell(seal(binary.BigEndian.AppendUint16(b, forward)))
	return st, nil
}

func (st *Stream) tell(b []byte) {
	st.s.control = append(st.s.control, &frame{buf: b})
	st.s.wake.Broadcast()
}

// Write queues p; it waits while the stream holds more than sendBuffer that no path has taken.
func (st *Stream) Write(p []byte) (int, error) {
	st.s.mu.Lock()
	defer st.s.mu.Unlock()
	n := 0
	for len(p) > 0 {
		for st.err == nil && !st.finished && st.unsent >= sendBuffer {
			st.cond.Wait()
		}
		if st.err != nil {
			return n, st.err
		}
		if st.finished {
			return n, io.ErrClosedPipe
		}
		var last *frame
		if len(st.out) > 0 {
			last = st.out[len(st.out)-1]
		}
		if last == nil || len(last.buf) >= dataHead+maxChunk {
			b := binary.BigEndian.AppendUint32(record(recData, 12+min(len(p), maxChunk)), st.id)
			last = &frame{buf: binary.BigEndian.AppendUint64(b, st.wrote)}
			st.out = append(st.out, last)
		}
		k := min(len(p), dataHead+maxChunk-len(last.buf))
		last.buf = append(last.buf, p[:k]...)
		p, n = p[k:], n+k
		st.wrote += uint64(k)
		st.unsent += k
		st.offer()
	}
	return n, nil
}

// offer puts the stream where the paths look; one that was idle goes first, so a click is not behind a download.
func (st *Stream) offer() {
	if st.queued || len(st.out) == 0 {
		return
	}
	st.queued = true
	st.s.ready = slices.Insert(st.s.ready, 0, st)
	st.s.wake.Broadcast()
}

// pull takes the next piece of data, or nil when there is none or the reader has no room.
func (st *Stream) pull() *frame {
	if st.err != nil || len(st.out) == 0 {
		return nil
	}
	f := st.out[0]
	size := len(f.buf) - dataHead
	if binary.BigEndian.Uint64(f.buf[recHead+4:])+uint64(size) > st.limit {
		return nil
	}
	st.out[0] = nil
	st.out = st.out[1:]
	st.unsent -= size
	seal(f.buf)
	st.cond.Broadcast()
	st.retireIfDone()
	return f
}

func (st *Stream) handle(kind byte, b []byte) (after func()) {
	switch kind {
	case recOpen:
		if !st.opened {
			st.opened, st.Forward = true, binary.BigEndian.Uint16(b)
			return func() { go st.s.onStream(st) }
		}
	case recData:
		st.accept(binary.BigEndian.Uint64(b), b[8:])
	case recFin:
		st.end, st.hasEnd = binary.BigEndian.Uint64(b), true
		st.cond.Broadcast()
	case recReset:
		st.fail(errReset)
	case recWindow:
		if v := binary.BigEndian.Uint64(b); v > st.limit {
			st.limit = v
			st.offer()
		}
	}
	return nil
}

// accept keeps a piece in order of its offset; what was read or is held already is dropped.
func (st *Stream) accept(at uint64, b []byte) {
	if st.readDone || at < st.read || at+uint64(len(b)) > st.promised {
		return
	}
	i, found := slices.BinarySearchFunc(st.in, at, func(p piece, at uint64) int {
		switch {
		case p.at < at:
			return -1
		case p.at > at:
			return 1
		}
		return 0
	})
	if found {
		return
	}
	st.in = slices.Insert(st.in, i, piece{at, b})
	if i == 0 {
		st.cond.Broadcast()
	}
}

// Read gives the data in order.
func (st *Stream) Read(p []byte) (int, error) {
	st.s.mu.Lock()
	defer st.s.mu.Unlock()
	for {
		if st.readDone {
			return 0, io.EOF
		}
		if len(st.in) > 0 && st.in[0].at == st.read {
			n := copy(p, st.in[0].b)
			st.read += uint64(n)
			if n == len(st.in[0].b) {
				st.in[0] = piece{}
				st.in = st.in[1:]
			} else {
				st.in[0].b, st.in[0].at = st.in[0].b[n:], st.read
			}
			st.widen()
			return n, nil
		}
		if st.hasEnd && st.read == st.end {
			st.readDone = true
			st.retireIfDone()
			return 0, io.EOF
		}
		if st.err != nil {
			return 0, st.err
		}
		st.cond.Wait()
	}
}

// widen promises the writer more room; a reader that empties half a window quickly gets a larger one.
func (st *Stream) widen() {
	if st.hasEnd && st.promised >= st.end || st.promised-st.read > st.window/2 {
		return
	}
	now := time.Now()
	if now.Sub(st.grew) < max(500*time.Millisecond, 6*st.s.rtt()) && st.window < lastWindow {
		st.window *= 2
	}
	st.grew = now
	st.promised = st.read + st.window
	st.tell(streamRecord(recWindow, st.id, st.promised))
}

// CloseWrite tells the other end that no more data comes.
func (st *Stream) CloseWrite() error {
	st.s.mu.Lock()
	defer st.s.mu.Unlock()
	if st.finished || st.err != nil {
		return st.err
	}
	st.finished = true
	st.tell(streamRecord(recFin, st.id, st.wrote))
	st.cond.Broadcast()
	st.retireIfDone()
	return nil
}

// Close ends both directions; data already written still arrives.
func (st *Stream) Close() error {
	_ = st.CloseWrite()
	st.s.mu.Lock()
	defer st.s.mu.Unlock()
	if !st.readDone && st.err == nil { // what still comes is thrown away, and must not wait for room
		st.tell(streamRecord(recWindow, st.id, 1<<62))
	}
	st.readDone, st.in = true, nil
	st.cond.Broadcast()
	st.retireIfDone()
	return nil
}

// Reset drops the stream at both ends at once.
func (st *Stream) Reset() {
	st.s.mu.Lock()
	defer st.s.mu.Unlock()
	if st.err == nil {
		st.tell(seal(binary.BigEndian.AppendUint32(record(recReset, 4), st.id)))
		st.fail(errReset)
	}
}

func (st *Stream) fail(err error) {
	if st.err == nil {
		st.err = err
	}
	st.out, st.in, st.unsent = nil, nil, 0
	st.forget()
	st.cond.Broadcast()
}

// retireIfDone forgets the stream once both directions ended and a path has taken all it had to send.
func (st *Stream) retireIfDone() {
	if st.finished && st.readDone && len(st.out) == 0 {
		st.forget()
	}
}

func (st *Stream) forget() {
	if st.s.streams[st.id] == st {
		delete(st.s.streams, st.id)
	}
}
