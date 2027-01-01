package dnstunnel

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/miekg/dns"
)

// A probe is a question of the entry that only the exit can answer. It shows what a resolver lets through:
// its delay, how large an answer may be and which record types it passes.
const (
	probePrefix = "p-" // never the start of a name of an engine, whose alphabets have no dash
	// probeName is how long the names of probes are, the length that VayDNS fills.
	probeName    = 101
	maxProbeSize = 1100
	macLen       = 10
)

var b32 = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

var errNotOurs = errors.New("the answer is not from the exit server")

func probeMAC(secret, what string, parts ...string) []byte {
	h := hmac.New(sha256.New, derive(secret, "probe"))
	for _, p := range append([]string{what}, parts...) {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return h.Sum(nil)[:macLen]
}

// probeQuestion makes a name that asks for size bytes under domain.
func probeQuestion(secret, domain string, size int) (name string, err error) {
	nonce := make([]byte, macLen)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	n, s := b32.EncodeToString(nonce), strconv.Itoa(size)
	name = probePrefix + n + "." + b32.EncodeToString(probeMAC(secret, "ask", n, s, domain)) + "-" + s
	for room := probeName - 2 - len(name) - 1 - len(domain); room > 1; room = probeName - 2 - len(name) - 1 - len(domain) {
		name += "." + strings.Repeat("x", min(room-1, 40))
	}
	return name + "." + domain + ".", nil
}

// readProbe finds out whether a name below domain is a probe made with the secret, and what it asks for.
func readProbe(secret, domain, name string) (nonce string, size int, ok bool) {
	labels := strings.SplitN(strings.ToLower(name), ".", 3)
	if len(labels) < 3 || !strings.HasPrefix(labels[0], probePrefix) {
		return "", 0, false
	}
	nonce = strings.TrimPrefix(labels[0], probePrefix)
	mac, s, _ := strings.Cut(labels[1], "-")
	got, err := b32.DecodeString(mac)
	size, sizeErr := strconv.Atoi(s)
	if err != nil || sizeErr != nil || !hmac.Equal(got, probeMAC(secret, "ask", nonce, s, domain)) {
		return "", 0, false
	}
	return nonce, min(max(size, macLen), maxProbeSize), true
}

// probeData is the proof that the exit answered, and bytes that nobody can squeeze after it.
func probeData(secret, nonce string, size int) []byte {
	out := probeMAC(secret, "answer", nonce)
	for i := 0; len(out) < size; i++ {
		sum := sha256.Sum256([]byte(nonce + strconv.Itoa(i)))
		out = append(out, sum[:]...)
	}
	return out[:size]
}

const probeKey = dns.SVCBKey(65400)

// answerProbe gives the reply of the exit to a query, nil when it is no probe of this tunnel.
func answerProbe(secret, domain string, query []byte) []byte {
	var m dns.Msg
	if m.Unpack(query) != nil || len(m.Question) != 1 {
		return nil
	}
	q := m.Question[0]
	nonce, size, ok := readProbe(secret, domain, q.Name)
	if !ok {
		return nil
	}
	r := new(dns.Msg)
	r.SetReply(&m)
	r.Authoritative, r.Compress = true, true // a large answer has to fit into 1232 bytes
	if m.IsEdns0() != nil {
		r.SetEdns0(1232, false)
	}
	head := dns.RR_Header{Name: q.Name, Rrtype: q.Qtype, Class: dns.ClassINET, Ttl: 0}
	data := probeData(secret, nonce, size)
	switch q.Qtype {
	case dns.TypeTXT:
		rr := &dns.TXT{Hdr: head}
		for text := b32.EncodeToString(data)[:size]; text != ""; {
			n := min(len(text), 255)
			rr.Txt, text = append(rr.Txt, text[:n]), text[n:]
		}
		r.Answer = []dns.RR{rr}
	case dns.TypeNULL:
		r.Answer = []dns.RR{&dns.NULL{Hdr: head, Data: string(data)}}
	case dns.TypeHTTPS:
		r.Answer = []dns.RR{&dns.HTTPS{SVCB: dns.SVCB{
			Hdr: head, Priority: 1, Target: ".",
			Value: []dns.SVCBKeyValue{&dns.SVCBLocal{KeyCode: probeKey, Data: data}},
		}}}
	case dns.TypeCNAME:
		r.Answer = []dns.RR{&dns.CNAME{Hdr: head, Target: b32.EncodeToString(data[:macLen]) + "." + domain + "."}}
	}
	out, err := r.Pack()
	if err != nil {
		return nil
	}
	return out
}

func checkProbe(secret, nonce string, size int, rr []dns.RR) error {
	want := probeData(secret, nonce, size)
	for _, a := range rr {
		var ok bool
		switch a := a.(type) {
		case *dns.TXT:
			ok = strings.Join(a.Txt, "") == b32.EncodeToString(want)[:size]
		case *dns.NULL:
			ok = a.Data == string(want)
		case *dns.HTTPS:
			for _, v := range a.Value {
				if l, isLocal := v.(*dns.SVCBLocal); isLocal && l.KeyCode == probeKey {
					ok = string(l.Data) == string(want)
				}
			}
		case *dns.CNAME:
			ok = strings.HasPrefix(strings.ToLower(a.Target), b32.EncodeToString(want[:macLen])+".")
		}
		if ok {
			return nil
		}
	}
	return errNotOurs
}

// newProbe makes the question for a probe, and the nonce that its answer is checked with.
func newProbe(secret, domain string, rrType uint16, size int) (m *dns.Msg, nonce string, err error) {
	name, err := probeQuestion(secret, domain, size)
	if err != nil {
		return nil, "", err
	}
	nonce, _, _ = strings.Cut(strings.TrimPrefix(name, probePrefix), ".")
	m = new(dns.Msg)
	m.SetQuestion(name, rrType)
	m.SetEdns0(1232, false)
	return m, nonce, nil
}

// ask sends one probe through a resolver and says how long the right answer took.
func ask(ctx context.Context, resolver, secret, domain string, rrType uint16, size int) (time.Duration, error) {
	m, nonce, err := newProbe(secret, domain, rrType, size)
	if err != nil {
		return 0, err
	}
	c := dns.Client{Net: "udp", UDPSize: 4096, Timeout: probeTimeout}
	r, rtt, err := c.ExchangeContext(ctx, m, resolver)
	if err != nil {
		return 0, err
	}
	return rtt, checkProbe(secret, nonce, size, r.Answer)
}

// Ask proves that the exit of a tunnel answers for domain through a DNS server, which can be the exit itself.
func Ask(ctx context.Context, server, secret, domain string) error {
	_, err := ask(ctx, server, secret, domain, dns.TypeTXT, smallAnswer)
	return err
}
