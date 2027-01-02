package dalan

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"maps"
	mrand "math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// A greeting is a random salt and a box only the two ends can open: an X25519 key, a hello or a status, and
// the open ports, with random padding. The answer's box is keyed with both salts.
const (
	saltSize     = 16
	greetingPad  = 500
	greetAgain   = 250 * time.Millisecond
	greetWait    = 6 * time.Second
	pendingFor   = 10 * time.Second
	maxPending   = 256
	saltsKept    = 1 << 16
	statusJoined = 1
	statusGone   = 2
)

var errNoAnswer = errors.New("no answer: this way may be filtered or closed")

func derive(secret, salt []byte, info string, n int) []byte {
	b, _ := hkdf.Key(sha256.New, secret, salt, info, n) // fails only for lengths far beyond ours
	return b
}

func box(secret string, salt []byte, info string) cipher.AEAD {
	return newLinkKeys([32]byte(derive([]byte(secret), salt, info, 32)), [32]byte{}).seal
}

func sealGreeting(secret string, salt, context []byte, info string, plain []byte) []byte {
	extra := make([]byte, mrand.IntN(greetingPad))
	plain = append([]byte{byte(len(plain) >> 8), byte(len(plain))}, plain...)
	return box(secret, append(bytes.Clone(salt), context...), info).Seal(bytes.Clone(salt), nonce(0), append(plain, extra...), nil)
}

func openGreeting(secret string, b, context []byte, info string) (salt, plain []byte, ok bool) {
	if len(b) < saltSize+sealSize+2+32 {
		return nil, nil, false
	}
	salt = bytes.Clone(b[:saltSize])
	plain, err := box(secret, append(bytes.Clone(salt), context...), info).Open(nil, nonce(0), b[saltSize:], nil)
	if err != nil {
		return nil, nil, false
	}
	n := int(plain[0])<<8 | int(plain[1])
	if n < 32 || len(plain) < 2+n {
		return nil, nil, false
	}
	return salt, plain[2 : 2+n], true
}

// sessionKeys mixes the exchanged keys with the secret, so a secret that leaks later opens nothing recorded.
func sessionKeys(secret string, own *ecdh.PrivateKey, peer, salts []byte, dialler bool) (linkKeys, bool) {
	pub, err := ecdh.X25519().NewPublicKey(peer)
	if err != nil {
		return linkKeys{}, false
	}
	shared, err := own.ECDH(pub)
	if err != nil {
		return linkKeys{}, false
	}
	b := derive(append(shared, secret...), salts, "dalan link", 64)
	out, in := [32]byte(b[:32]), [32]byte(b[32:])
	if !dialler {
		out, in = in, out
	}
	return newLinkKeys(out, in), true
}

func newSalt() []byte {
	b := make([]byte, saltSize)
	_, _ = io.ReadFull(rand.Reader, b)
	return b
}

// linkSet passes packets to the links of one end. Links of many tunnels may meet in one, so the link that an
// address used last is asked first.
type linkSet struct {
	mu    sync.RWMutex
	links []*link
	near  map[netip.Addr]*link
}

func (u *linkSet) add(l *link) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.links = append([]*link{l}, u.links...)
}

func (u *linkSet) remove(l *link) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.links = slices.DeleteFunc(slices.Clone(u.links), func(x *link) bool { return x == l })
	maps.DeleteFunc(u.near, func(_ netip.Addr, x *link) bool { return x == l })
}

func (u *linkSet) receive(b []byte, at netip.AddrPort, via int) bool {
	from := at.Addr()
	u.mu.RLock()
	links, near := u.links, u.near[from]
	u.mu.RUnlock()
	if near != nil && near.takes(b, at, via) {
		return true
	}
	for _, l := range links {
		if l == near || !l.takes(b, at, via) {
			continue
		}
		u.mu.Lock()
		if u.near == nil {
			u.near = map[netip.Addr]*link{}
		}
		if slices.Contains(u.links, l) {
			u.near[from] = l
		}
		u.mu.Unlock()
		return true
	}
	return false
}

// takes is Receive for a packet that came from at to the port via of this server.
func (l *link) takes(b []byte, at netip.AddrPort, via int) bool {
	if !l.Receive(b) {
		return false
	}
	if l.hear != nil {
		l.hear(at, via)
	}
	return true
}

// newRoute is what a greeting agreed on; the caller makes a link of it.
type newRoute struct {
	h    hello
	keys linkKeys
	rtt  time.Duration
	from netip.Addr // where a greeting came from
	route
}

type try struct {
	salt []byte
	key  *ecdh.PrivateKey
	at   time.Time
}

// dialler greets the listening end.
type dialler struct {
	secret  string
	hop     int
	own     wires
	links   linkSet
	mu      sync.Mutex
	waiting map[chan []byte]struct{}
}

func newDialler(secret string, hop int, open func(taker) (wires, error)) (*dialler, error) {
	d := &dialler{secret: secret, hop: hop, waiting: map[chan []byte]struct{}{}}
	var err error
	d.own, err = open(func(b []byte, from netip.AddrPort, via int) bool {
		if d.links.receive(b, from, via) {
			return true
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		for answers := range d.waiting {
			select {
			case answers <- bytes.Clone(b):
			default:
			}
		}
		return false
	})
	return d, err
}

func (d *dialler) greet(ctx context.Context, host string, first, count int, h hello) (*newRoute, error) {
	addrs, err := (&net.Resolver{}).LookupNetIP(ctx, "ip4", host)
	if err != nil {
		return nil, err
	}
	peer := addrs[0].Unmap()
	answers := make(chan []byte, 16)
	d.mu.Lock()
	d.waiting[answers] = struct{}{}
	d.mu.Unlock()
	defer func() { d.mu.Lock(); delete(d.waiting, answers); d.mu.Unlock() }()
	var own []byte // tells the other end whether a NAT stands in between
	if a, ok := localFor(peer); ok {
		own = a.AsSlice()
	}
	ctx, cancel := context.WithTimeout(ctx, greetWait)
	defer cancel()
	again := time.NewTicker(greetAgain)
	defer again.Stop()
	var tries []try
	for {
		key, err := ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		t := try{newSalt(), key, time.Now()}
		tries = append(tries, t)
		plain := append(append(key.PublicKey().Bytes(), h.bytes()...), d.own.open().bytes()...)
		plain = append(plain, own...)
		d.own.sendAny(sealGreeting(d.secret, t.salt, nil, "dalan hello", plain), netip.AddrPortFrom(peer, uint16(first+mrand.IntN(count))), anyPort)
	wait:
		for {
			select {
			case b := <-answers:
				if r, err := d.answer(b, tries, peer); r != nil || err != nil {
					if r != nil {
						r.h = h
					}
					return r, err
				}
			case <-again.C:
				break wait
			case <-ctx.Done():
				return nil, errNoAnswer
			}
		}
	}
}

func (d *dialler) answer(b []byte, tries []try, peer netip.Addr) (*newRoute, error) {
	for _, t := range tries {
		salt, plain, ok := openGreeting(d.secret, b, t.salt, "dalan answer")
		if !ok || len(plain) < 33 {
			continue
		}
		if plain[32] == statusGone {
			return nil, errSessionGone
		}
		open, ok := readPortSet(plain[33:])
		keys, good := sessionKeys(d.secret, t.key, plain[:32], append(bytes.Clone(t.salt), salt...), true)
		if ok && good {
			return &newRoute{keys: keys, rtt: time.Since(t.at), route: d.own.route(peer, open, d.hop, false)}, nil
		}
	}
	return nil, nil
}

// greeter is one tunnel that waits for greetings.
type greeter struct {
	secret string
	hop    int
	known  func(hello) bool
	joined func(*linkSet, *newRoute, []byte)
}

// answerer answers greetings for the tunnels that share its wires. A link counts only once the dialling end has
// used it, so a copied greeting changes nothing.
type answerer struct {
	own   wires
	links linkSet

	mu       sync.Mutex
	greeters []*greeter
	pending  []pendingRoute
	salts    seenSalts
}

type pendingRoute struct {
	newRoute
	by *greeter
	at time.Time
}

func newAnswerer(open func(taker) (wires, error)) (*answerer, error) {
	u := &answerer{}
	ready := make(chan struct{})
	var err error
	u.own, err = open(func(b []byte, from netip.AddrPort, via int) bool {
		<-ready
		return u.take(b, from, via)
	})
	close(ready)
	return u, err
}

func (u *answerer) enter(g *greeter) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.greeters = append(slices.Clone(u.greeters), g)
}

func (u *answerer) leave(g *greeter) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.greeters = slices.DeleteFunc(slices.Clone(u.greeters), func(x *greeter) bool { return x == g })
	u.pending = slices.DeleteFunc(u.pending, func(p pendingRoute) bool { return p.by == g })
}

func (u *answerer) take(b []byte, from netip.AddrPort, via int) bool {
	if u.links.receive(b, from, via) {
		return true
	}
	if p := u.promote(b); p != nil {
		if p.hear != nil {
			p.hear(from, via)
		}
		p.by.joined(&u.links, &p.newRoute, b)
		return true
	}
	u.mu.Lock()
	greeters := u.greeters
	u.mu.Unlock()
	for _, g := range greeters {
		salt, plain, ok := openGreeting(g.secret, b, nil, "dalan hello")
		if !ok {
			continue
		}
		if !u.salts.fresh(salt) {
			return false
		}
		u.reply(g, salt, plain, from, via)
		return true
	}
	return false
}

func (u *answerer) promote(b []byte) *pendingRoute {
	u.mu.Lock()
	defer u.mu.Unlock()
	for i, p := range u.pending {
		if _, _, ok := p.keys.unpack(b); ok {
			u.pending = append(u.pending[:i:i], u.pending[i+1:]...)
			return &p
		}
	}
	return nil
}

// seenSalts remembers the greetings that came; one that somebody recorded is not answered again.
type seenSalts struct {
	mu   sync.Mutex
	kept [2]map[string]struct{}
}

func (u *seenSalts) fresh(salt []byte) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	k := string(salt)
	for _, m := range u.kept {
		if _, old := m[k]; old {
			return false
		}
	}
	if u.kept[0] == nil || len(u.kept[0]) >= saltsKept {
		u.kept[0], u.kept[1] = map[string]struct{}{}, u.kept[0]
	}
	u.kept[0][k] = struct{}{}
	return true
}

func (u *answerer) reply(g *greeter, theirs, plain []byte, from netip.AddrPort, via int) {
	if len(plain) < 32+helloSize {
		return
	}
	h := readHelloBytes(plain[32:])
	open, ok := readPortSet(plain[32+helloSize:])
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if !ok || err != nil {
		return
	}
	salt := newSalt()
	keys, ok := sessionKeys(g.secret, key, plain[:32], append(bytes.Clone(theirs), salt...), false)
	if !ok {
		return
	}
	status := byte(statusGone)
	if g.known(h) {
		status = statusJoined
		peer := from.Addr().Unmap()
		own, told := netip.AddrFromSlice(plain[32+helloSize+open.size():])
		r := newRoute{h: h, keys: keys, from: peer, route: u.own.route(peer, open, g.hop, told && own != peer)}
		u.mu.Lock()
		now := time.Now()
		for len(u.pending) > 0 && (len(u.pending) >= maxPending || now.Sub(u.pending[0].at) > pendingFor) {
			u.pending = u.pending[1:]
		}
		u.pending = append(u.pending, pendingRoute{r, g, now})
		u.mu.Unlock()
	}
	answer := append(append(key.PublicKey().Bytes(), status), u.own.open().bytes()...)
	u.own.sendAny(sealGreeting(g.secret, salt, theirs, "dalan answer", answer), from, via)
}
