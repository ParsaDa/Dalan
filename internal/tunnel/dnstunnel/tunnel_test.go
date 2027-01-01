package dnstunnel

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

const testSecret = "0123456789abcdef0123456789abcdef"

var quick = timing{
	betweenProbes: time.Millisecond, recheck: 300 * time.Millisecond, search: time.Second, searchSoon: 200 * time.Millisecond,
	health: 300 * time.Millisecond, statusEvery: 50 * time.Millisecond,
}

// fakeResolver passes queries on to the exit as a resolver does, as far as allow lets them.
type fakeResolver struct {
	addr  string
	allow atomic.Pointer[func(m *dns.Msg) bool]
}

func newResolver(t *testing.T, exit string, allow func(m *dns.Msg) bool) *fakeResolver {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	r := &fakeResolver{addr: c.LocalAddr().String()}
	r.allow.Store(&allow)
	go func() {
		buf := make([]byte, 65535)
		for {
			n, from, err := c.ReadFrom(buf)
			if err != nil {
				return
			}
			q := bytes.Clone(buf[:n])
			var m dns.Msg
			if m.Unpack(q) != nil || !(*r.allow.Load())(&m) {
				continue
			}
			go func() {
				up, err := net.Dial("udp", exit)
				if err != nil {
					return
				}
				defer up.Close()
				_ = up.SetDeadline(time.Now().Add(5 * time.Second))
				_, _ = up.Write(q)
				answer := make([]byte, 65535)
				if n, err := up.Read(answer); err == nil {
					_, _ = c.WriteTo(answer[:n], from)
				}
			}()
		}
	}()
	return r
}

func everything(*dns.Msg) bool { return true }

func freeAddr(t *testing.T, network string) string {
	t.Helper()
	if network == "udp" {
		c, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().String()
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// relayThatAnswers stands in for the relay of Xray: a SOCKS greeting gets its answer, anything else comes back.
func relayThatAnswers(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				first := make([]byte, 3)
				if _, err := io.ReadFull(c, first); err != nil {
					return
				}
				if first[0] == 5 {
					_, _ = c.Write([]byte{5, 2})
					return
				}
				_, _ = c.Write(first)
				_, _ = io.Copy(c, c)
			}()
		}
	}()
	return l.Addr().String()
}

// pair runs both ends of a tunnel with the given domains and gives the entry's config and status.
func pair(t *testing.T, master, vay string, allow func(m *dns.Msg) bool, resolvers int) (Config, func() DNSStatus, []*fakeResolver) {
	t.Helper()
	dir := t.TempDir()
	exitConf := Config{
		Name: "t", Secret: testSecret, MasterDomain: master, VayDomain: vay,
		Relay: relayThatAnswers(t), Listen: freeAddr(t, "udp"), Status: filepath.Join(dir, "exit"),
	}
	exitHub := newHub(context.Background(), quick)
	t.Cleanup(exitHub.close)
	exitHub.apply(map[string]Config{"t": exitConf})
	waitFor(t, 5*time.Second, "the exit", func() bool { s, err := ReadStatus(exitConf.Status); return err == nil && s.Problem == "" })

	entry := exitConf
	entry.Entry, entry.Listen, entry.Relay, entry.OnlyOwn = true, "", freeAddr(t, "tcp"), true
	entry.Status, entry.Known = filepath.Join(dir, "entry"), filepath.Join(dir, "known")
	var list []*fakeResolver
	for range resolvers {
		r := newResolver(t, exitConf.Listen, allow)
		list, entry.Resolvers = append(list, r), append(entry.Resolvers, r.addr)
	}
	entryHub := newHub(context.Background(), quick)
	t.Cleanup(entryHub.close)
	entryHub.apply(map[string]Config{"t": entry})
	return entry, func() DNSStatus {
		s, err := ReadStatus(entry.Status)
		if err != nil {
			return DNSStatus{}
		}
		return *s
	}, list
}

func waitFor(t *testing.T, limit time.Duration, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("%s did not happen within %v", what, limit)
}

func engineUp(s DNSStatus, id string) bool {
	return slices.ContainsFunc(s.Engines, func(e DNSEngine) bool { return e.ID == id && e.Up })
}

// sendThrough sends data through the entry and wants the same bytes back.
func sendThrough(t *testing.T, relay string, size int) {
	t.Helper()
	data := make([]byte, size)
	_, _ = rand.Read(data)
	data[0] = 'x'
	c, err := net.Dial("tcp", relay)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(60 * time.Second))
	go func() { _, _ = c.Write(data) }()
	got := make([]byte, size)
	if _, err := io.ReadFull(c, got); err != nil {
		t.Fatalf("reading what came back: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("the bytes changed on the way")
	}
}

func TestEachEngineCarriesStreams(t *testing.T) {
	for _, tc := range []struct{ engine, master, vay string }{
		{EngineVay, "", "v.example.com"},
		{EngineMaster, "m.example.com", ""},
	} {
		t.Run(tc.engine, func(t *testing.T) {
			entry, status, _ := pair(t, tc.master, tc.vay, everything, 2)
			waitFor(t, 60*time.Second, tc.engine+" up", func() bool { return engineUp(status(), tc.engine) })
			sendThrough(t, entry.Relay, 200<<10)
			waitFor(t, 5*time.Second, "the count of the bytes", func() bool { return status().Down >= 200<<10 })
		})
	}
}

func TestTunnelGoesOnWhenTXTIsBlocked(t *testing.T) {
	noTXT := func(m *dns.Msg) bool { return m.Question[0].Qtype != dns.TypeTXT }
	entry, status, _ := pair(t, "m.example.com", "v.example.com", noTXT, 2)
	waitFor(t, 60*time.Second, "VayDNS up", func() bool { return engineUp(status(), EngineVay) })
	if s := status(); s.Record != "https" || engineUp(s, EngineMaster) {
		t.Fatalf("record %q, master up %v; want https and only VayDNS", s.Record, engineUp(s, EngineMaster))
	}
	sendThrough(t, entry.Relay, 50<<10)
}

func TestResolverThatStopsAnsweringRests(t *testing.T) {
	entry, status, list := pair(t, "", "v.example.com", everything, 3)
	waitFor(t, 30*time.Second, "three main resolvers", func() bool {
		n := 0
		for _, r := range status().Resolvers {
			if r.State == StateMain && r.Own {
				n++
			}
		}
		return n == 3
	})
	silent := func(*dns.Msg) bool { return false }
	list[0].allow.Store(&silent)
	waitFor(t, 40*time.Second, "its rest", func() bool {
		return slices.ContainsFunc(status().Resolvers, func(r DNSResolver) bool { return r.Addr == list[0].addr && r.State == StateResting })
	})
	sendThrough(t, entry.Relay, 20<<10)
}

func TestExitAnswersOnlyProbesMadeWithTheSecret(t *testing.T) {
	name, err := probeQuestion(testSecret, "v.example.com", bigAnswer)
	if err != nil {
		t.Fatal(err)
	}
	if wire := len(name) + 1; wire != probeName && wire != probeName-1 {
		t.Fatalf("the probe has a name of %d bytes, want %d", wire, probeName)
	}
	m := new(dns.Msg)
	m.SetQuestion(name, dns.TypeTXT)
	q, _ := m.Pack()
	if answerProbe("another secret of the same length", "v.example.com", q) != nil {
		t.Fatal("an exit with another secret answered")
	}
	raw := answerProbe(testSecret, "v.example.com", q)
	var r dns.Msg
	if err := r.Unpack(raw); err != nil {
		t.Fatal(err)
	}
	nonce, _, _ := strings.Cut(strings.TrimPrefix(name, probePrefix), ".")
	if err := checkProbe(testSecret, nonce, bigAnswer, r.Answer); err != nil {
		t.Fatal(err)
	}
	forged := []dns.RR{&dns.TXT{Txt: []string{"v=spf1 -all"}}}
	if err := checkProbe(testSecret, nonce, bigAnswer, forged); !errors.Is(err, errNotOurs) {
		t.Fatalf("a forged answer gave %v", err)
	}
}

func TestExitSaysWhoHoldsItsPort(t *testing.T) {
	busy, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	c := Config{
		Name: "t", Secret: testSecret, VayDomain: "v.example.com", Relay: "127.0.0.1:1",
		Listen: busy.LocalAddr().String(), Status: filepath.Join(t.TempDir(), "s"),
	}
	h := newHub(context.Background(), quick)
	defer h.close()
	h.apply(map[string]Config{"t": c})
	waitFor(t, 5*time.Second, "the problem", func() bool {
		s, err := ReadStatus(c.Status)
		return err == nil && strings.Contains(s.Problem, "another DNS program on this server uses it")
	})
}

func TestCommonRecordTakesTheTypeThatMostPass(t *testing.T) {
	list := func(types ...string) (out []*resolver) {
		for _, r := range types {
			out = append(out, &resolver{record: r})
		}
		return out
	}
	for want, in := range map[string][]*resolver{
		"txt":   list("txt", "https"),
		"https": list("txt", "https", "https", "https"),
		"null":  list("txt", "https", "null", "null", "cname"),
		"":      nil,
	} {
		if got := commonRecord(in); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestExitsShareOnePortAndComeAndGo(t *testing.T) {
	listen := freeAddr(t, "udp")
	conf := func(n string) Config {
		return Config{Name: n, Secret: testSecret + n, MasterDomain: "m" + n + ".example.com", VayDomain: "v" + n + ".example.com", Relay: "127.0.0.1:1", Listen: listen}
	}
	answers := func(n string) bool {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		return Ask(ctx, listen, testSecret+n, "m"+n+".example.com") == nil && Ask(ctx, listen, testSecret+n, "v"+n+".example.com") == nil
	}
	h := newHub(context.Background(), quick)
	defer h.close()
	h.apply(map[string]Config{"a": conf("1")})
	waitFor(t, 5*time.Second, "the first exit", func() bool { return answers("1") })
	h.apply(map[string]Config{"a": conf("1"), "b": conf("2")})
	waitFor(t, 5*time.Second, "the second exit", func() bool { return answers("1") && answers("2") })
	h.apply(map[string]Config{"b": conf("2")})
	waitFor(t, 5*time.Second, "the end of the first exit", func() bool { return !answers("1") && answers("2") })
}
