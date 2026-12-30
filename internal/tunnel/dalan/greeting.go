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
	mrand "math/rand/v2"
	"net"
	"net/netip"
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
	maxPending   = 32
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

// linkSet passes packets to the links of one end.
type linkSet struct {
	mu    sync.RWMutex
	links []*link
}

func (u *linkSet) add(l *link) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.links = append([]*link{l}, u.links...)
}

func (u *linkSet) remove(l *link) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for i, x := range u.links {
		if x == l {
			u.links = append(append([]*link(nil), u.links[:i]...), u.links[i+1:]...)
			return
		}
	}
}

func (u *linkSet) receive(b []byte) bool {
	u.mu.RLock()
	links := u.links
	u.mu.RUnlock()
	for _, l := range links {
		if l.Receive(b) {
			return true
		}
	}
	return false
}

// newRoute is what a greeting agreed on; the caller makes a link of it.
type newRoute struct {
	h    hello
	keys linkKeys
	rtt  time.Duration
	send func([]byte)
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
	waiting chan []byte
}

func newDialler(secret string, hop int, open func(taker) (wires, error)) (*dialler, error) {
	d := &dialler{secret: secret, hop: hop}
	var err error
	d.own, err = open(func(b []byte, _ netip.AddrPort) bool {
		if d.links.receive(b) {
			return true
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.waiting != nil {
			select {
			case d.waiting <- bytes.Clone(b):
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
	d.waiting = answers
	d.mu.Unlock()
	defer func() { d.mu.Lock(); d.waiting = nil; d.mu.Unlock() }()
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
		d.own.sendAny(sealGreeting(d.secret, t.salt, nil, "dalan hello", plain), netip.AddrPortFrom(peer, uint16(first+mrand.IntN(count))))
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
			return &newRoute{keys: keys, rtt: time.Since(t.at), send: d.own.route(peer, open, d.hop)}, nil
		}
	}
	return nil, nil
}

// answerer answers greetings. A link counts only once the dialling end has used it, so a copied greeting
// changes nothing.
type answerer struct {
	secret string
	hop    int
	known  func(hello) bool
	joined func(*linkSet, *newRoute, []byte)
	own    wires
	links  linkSet

	mu      sync.Mutex
	pending []pendingRoute
	salts   [2]map[string]struct{}
}

type pendingRoute struct {
	newRoute
	at time.Time
}

func newAnswerer(secret string, hop int, open func(taker) (wires, error), known func(hello) bool, joined func(*linkSet, *newRoute, []byte)) (*answerer, error) {
	u := &answerer{secret: secret, hop: hop, known: known, joined: joined, salts: [2]map[string]struct{}{{}, {}}}
	ready := make(chan struct{})
	var err error
	u.own, err = open(func(b []byte, from netip.AddrPort) bool {
		<-ready
		return u.take(b, from)
	})
	close(ready)
	return u, err
}

func (u *answerer) take(b []byte, from netip.AddrPort) bool {
	if u.links.receive(b) {
		return true
	}
	if r := u.promote(b); r != nil {
		u.joined(&u.links, r, b)
		return true
	}
	salt, plain, ok := openGreeting(u.secret, b, nil, "dalan hello")
	if !ok || !u.fresh(salt) {
		return false
	}
	u.reply(salt, plain, from)
	return true
}

func (u *answerer) promote(b []byte) *newRoute {
	u.mu.Lock()
	defer u.mu.Unlock()
	for i, p := range u.pending {
		if _, _, ok := p.keys.unpack(b); ok {
			u.pending = append(u.pending[:i:i], u.pending[i+1:]...)
			return &p.newRoute
		}
	}
	return nil
}

// fresh says whether a salt is new; a greeting that somebody recorded is not answered again.
func (u *answerer) fresh(salt []byte) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	k := string(salt)
	for _, m := range u.salts {
		if _, old := m[k]; old {
			return false
		}
	}
	if len(u.salts[0]) >= saltsKept {
		u.salts[0], u.salts[1] = map[string]struct{}{}, u.salts[0]
	}
	u.salts[0][k] = struct{}{}
	return true
}

func (u *answerer) reply(theirs, plain []byte, from netip.AddrPort) {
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
	keys, ok := sessionKeys(u.secret, key, plain[:32], append(bytes.Clone(theirs), salt...), false)
	if !ok {
		return
	}
	status := byte(statusGone)
	if u.known(h) {
		status = statusJoined
		r := newRoute{h: h, keys: keys, send: u.own.route(from.Addr().Unmap(), open, u.hop)}
		u.mu.Lock()
		now := time.Now()
		for len(u.pending) > 0 && (len(u.pending) >= maxPending || now.Sub(u.pending[0].at) > pendingFor) {
			u.pending = u.pending[1:]
		}
		u.pending = append(u.pending, pendingRoute{r, now})
		u.mu.Unlock()
	}
	answer := append(append(key.PublicKey().Bytes(), status), u.own.open().bytes()...)
	u.own.sendAny(sealGreeting(u.secret, salt, theirs, "dalan answer", answer), from)
}
