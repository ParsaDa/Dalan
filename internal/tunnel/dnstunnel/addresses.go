package dnstunnel

import (
	"bufio"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
)

// maxWord is longer than any address; more of a word is thrown away, so a file of one line costs nothing.
const maxWord = 64

// span is a run of addresses in a row, as 128-bit numbers, with IPv4 in its mapped form.
type span struct {
	hi, lo uint64
	n      uint64
	end    uint64 // how many addresses there are up to and including this span
	port   uint16
}

// Addresses is a list of resolvers of any length. Networks and neighbours take the room of one address.
type Addresses struct {
	spans []span
	// Repeats is how many of the addresses stood in the list more than once.
	Repeats uint64
}

// Total is how many different addresses there are.
func (a *Addresses) Total() uint64 {
	if len(a.spans) == 0 {
		return 0
	}
	return a.spans[len(a.spans)-1].end
}

// At gives an address by its place, from 0 to Total.
func (a *Addresses) At(i uint64) netip.AddrPort {
	at, _ := slices.BinarySearchFunc(a.spans, i, func(s span, i uint64) int {
		if s.end <= i {
			return -1
		}
		return 1
	})
	s := a.spans[at]
	var b [16]byte
	binary.BigEndian.PutUint64(b[:], s.hi)
	binary.BigEndian.PutUint64(b[8:], s.lo+(i-(s.end-s.n)))
	return netip.AddrPortFrom(netip.AddrFrom16(b).Unmap(), s.port)
}

func (a *Addresses) add(ap netip.AddrPort, n uint64) {
	ip := ap.Addr().WithZone("")
	if ip.IsLoopback() || ip.IsUnspecified() && n == 1 || ip.IsMulticast() {
		return
	}
	b := ip.As16()
	a.spans = append(a.spans, span{hi: binary.BigEndian.Uint64(b[:]), lo: binary.BigEndian.Uint64(b[8:]), n: n, port: ap.Port()})
}

// settle sorts the spans, joins the ones that touch and counts what stood there twice.
func (a *Addresses) settle() {
	slices.SortFunc(a.spans, func(x, y span) int {
		return cmp.Or(cmp.Compare(x.port, y.port), cmp.Compare(x.hi, y.hi), cmp.Compare(x.lo, y.lo))
	})
	out := a.spans[:0]
	for _, s := range a.spans {
		if len(out) > 0 {
			last := &out[len(out)-1]
			if apart := s.lo - last.lo; last.port == s.port && last.hi == s.hi && apart <= last.n {
				joined := max(last.n, apart+s.n)
				a.Repeats += last.n + s.n - joined
				last.n = joined
				continue
			}
		}
		out = append(out, s)
	}
	a.spans = slices.Clip(out)
	var end uint64
	for i := range a.spans {
		end += a.spans[i].n
		a.spans[i].end = end
	}
}

// ReadAddresses finds the addresses in a list of any form and length: lines, commas, CSV, JSON, networks such
// as 10.0.0.0/24. What is no address is passed over, and so is the rest of a line after #.
func ReadAddresses(from io.Reader) (*Addresses, error) {
	out := &Addresses{}
	in := bufio.NewReaderSize(from, 1<<16)
	var word strings.Builder
	comment := false
	for {
		r, _, err := in.ReadRune()
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("read the list: %w", err)
		}
		if err == nil && comment {
			comment = r != '\n'
			continue
		}
		if err == nil && r != '#' && !strings.ContainsRune(" \t\r\n,;|\"'{}()<>\ufeff", r) {
			if word.Len() < maxWord {
				word.WriteRune(r)
			}
			continue
		}
		if word.Len() > 0 {
			if err := out.word(word.String()); err != nil {
				return nil, err
			}
			word.Reset()
		}
		if err != nil {
			break
		}
		comment = r == '#'
	}
	out.settle()
	if out.Total() == 0 {
		return nil, errors.New("no address of a resolver was found in the file")
	}
	return out, nil
}

func (a *Addresses) word(word string) error {
	word = strings.TrimPrefix(word, "udp://")
	if strings.Count(word, "[") != strings.Count(word, "]") {
		word = strings.Trim(word, "[]")
	}
	if network, err := netip.ParsePrefix(word); err == nil {
		bits := network.Addr().BitLen() - network.Bits()
		if bits > 32 { // more than all of IPv4 could not be asked in a lifetime
			return fmt.Errorf("the network %s is too large to go through; use a /96 or a smaller one", word)
		}
		a.add(netip.AddrPortFrom(network.Masked().Addr().Unmap(), 53), 1<<bits)
		return nil
	}
	if addr, err := CleanResolver(word); err == nil {
		a.add(netip.MustParseAddrPort(addr), 1)
	}
	return nil
}
