package dalan

import "encoding/binary"

const (
	dgramQueued     = 2048
	dgramWindowBits = 8192
	// smallDatagram is the largest packet sent over two paths: games and calls, not downloads.
	smallDatagram = 400
)

type dgram struct {
	buf   []byte
	twice bool
	path  uint32
}

// dgramQueue holds packets that are worth nothing when late; the oldest is dropped when it is full.
type dgramQueue struct {
	next uint64
	q    []dgram
}

func (d *dgramQueue) take(path uint32, choice bool, put func([]byte) bool) {
	keep := d.q[:0]
	for i, g := range d.q {
		if g.path == path && choice {
			keep = append(keep, g)
			continue
		}
		again := g.path == 0 && g.twice && choice
		more := put(g.buf)
		if again {
			g.path = path
			keep = append(keep, g)
		}
		if !more {
			keep = append(keep, d.q[i+1:]...)
			break
		}
	}
	clear(d.q[len(keep):])
	d.q = keep
}

// SendDatagram sends one packet of a flow. It is not repeated when lost; a small one goes over two paths.
func (s *Session) SendDatagram(flow uint32, forward uint16, p []byte) {
	if len(p) > maxRecord-14 {
		return
	}
	b := record(recDatagram, 14+len(p))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dgrams.next++
	b = binary.BigEndian.AppendUint64(b, s.dgrams.next)
	b = binary.BigEndian.AppendUint32(b, flow)
	b = binary.BigEndian.AppendUint16(b, forward)
	if len(s.dgrams.q) >= dgramQueued {
		s.dgrams.q = s.dgrams.q[1:]
	}
	s.dgrams.q = append(s.dgrams.q, dgram{buf: seal(append(b, p...)), twice: len(p) <= smallDatagram})
	s.wake.Broadcast()
}

// dgramWindow says whether a packet number is new, over the last dgramWindowBits numbers.
type dgramWindow struct {
	top  uint64
	bits [dgramWindowBits / 64]uint64
}

func (w *dgramWindow) first(n uint64) bool {
	if n+dgramWindowBits <= w.top {
		return false
	}
	if n > w.top {
		for i := max(w.top+1, n-min(n, dgramWindowBits-1)); i <= n; i++ {
			w.bits[i%dgramWindowBits/64] &^= 1 << (i % 64)
		}
		w.top = n
	}
	word, bit := &w.bits[n%dgramWindowBits/64], uint64(1)<<(n%64)
	if *word&bit != 0 {
		return false
	}
	*word |= bit
	return true
}
