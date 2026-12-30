package dnspick

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/miekg/dns"

	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func TestTheBackupHasToFilterWhatTheMainOneFilters(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    Choice
		weak bool
		bad  bool
	}{
		{name: "nothing chosen", c: Choice{}},
		{name: "family with an open backup", c: Choice{Main: "cloudflare-family", Backup: "google"}, weak: true},
		{name: "family with an ad blocker", c: Choice{Main: "cloudflare-family", Backup: "adguard"}, weak: true},
		{name: "ads with an unknown address", c: Choice{Main: "adguard", Backup: "10.0.0.1"}, weak: true},
		{name: "family with family", c: Choice{Main: "cloudflare-family", Backup: "adguard-family"}},
		{name: "open with a filtering backup", c: Choice{Main: "google", Backup: "quad9"}},
		{name: "own address with port", c: Choice{Main: "10.0.0.1:5353", Backup: "google"}},
		{name: "own HTTPS address", c: Choice{Main: "https://dns.example.com/dns-query"}},
		{name: "same twice", c: Choice{Main: "google", Backup: "google"}, bad: true},
		{name: "backup alone", c: Choice{Backup: "google"}, bad: true},
		{name: "a name is no address", c: Choice{Main: "dns.example.com"}, bad: true},
		{name: "plain http", c: Choice{Main: "http://dns.example.com/dns-query"}, bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.c.Validate()
			if errors.Is(err, ErrWeakerBackup) != tc.weak || (err != nil) != (tc.weak || tc.bad) {
				t.Fatalf("Validate(%+v) = %v", tc.c, err)
			}
		})
	}
}

func section(t *testing.T, raw json_util.RawMessage) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOnlyDNSThatLeavesHereIsAnswered(t *testing.T) {
	cfg := &xray.Config{
		OutboundConfigs: json_util.RawMessage(`[{"tag":"direct","protocol":"freedom"},{"tag":"tunnel-de","protocol":"vless"},{"tag":"chained","protocol":"freedom","streamSettings":{"sockopt":{"dialerProxy":"warp"}}}]`),
		RouterConfig: json_util.RawMessage(`{"rules":[
			{"type":"field","inboundTag":["to-de"],"outboundTag":"tunnel-de"},
			{"type":"field","inboundTag":["relay"],"outboundTag":"direct","ruleTag":"mine"},
			{"type":"field","ip":["10.0.0.5"],"port":"53","outboundTag":"direct"},
			{"type":"field","inboundTag":["x"],"outboundTag":"chained"}]}`),
	}
	if err := Apply(cfg, Choice{Main: "google", Answer: true}); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range section(t, cfg.RouterConfig)["rules"].([]any) {
		rule := r.(map[string]any)
		in, _ := json.Marshal(rule["inboundTag"])
		port, _ := rule["port"].(string)
		tag, _ := rule["ruleTag"].(string)
		got = append(got, strings.Join([]string{string(in), port, rule["outboundTag"].(string), tag}, " "))
	}
	want := []string{
		`["to-de"]  tunnel-de `,
		`["relay"] 53 dalan-dns `,
		`["relay"]  direct mine`,
		`null 53 direct `,
		`["x"]  chained `,
		`null 53 dalan-dns `,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rules:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestWhatTheAdminSetByHandStays(t *testing.T) {
	cfg := &xray.Config{
		DNSConfig:       json_util.RawMessage(`{"hosts":{"a.test":"1.2.3.4"},"servers":["8.8.8.8",{"address":"10.0.0.1","domains":["domain:corp.test"]}]}`),
		OutboundConfigs: json_util.RawMessage(`[{"tag":"direct","protocol":"freedom","settings":{"domainStrategy":"UseIPv6","finalRules":[{"action":"allow"}]}}]`),
	}
	if err := Apply(cfg, Choice{Main: "cloudflare", Backup: "google", Doh: true}); err != nil {
		t.Fatal(err)
	}
	got := section(t, cfg.DNSConfig)
	if hosts, _ := json.Marshal(got["hosts"]); string(hosts) != `{"a.test":"1.2.3.4"}` {
		t.Errorf("hosts = %s", hosts)
	}
	var addresses []string
	for _, s := range got["servers"].([]any) {
		addresses = append(addresses, s.(map[string]any)["address"].(string))
	}
	if want := []string{"10.0.0.1", "https+local://cloudflare-dns.com/dns-query", "https+local://dns.google/dns-query"}; !reflect.DeepEqual(addresses, want) {
		t.Errorf("servers = %v, want %v", addresses, want)
	}
	var out []map[string]any
	_ = json.Unmarshal(cfg.OutboundConfigs, &out)
	if len(out) != 1 {
		t.Fatalf("%d outbounds, want no DNS outbound while users' DNS is left alone", len(out))
	}
	sockopt := out[0]["streamSettings"].(map[string]any)["sockopt"].(map[string]any)
	if sockopt["domainStrategy"] != "ForceIPv6" {
		t.Errorf("domainStrategy = %v, want the admin's IPv6 kept", sockopt["domainStrategy"])
	}
}

func TestNoChoiceLeavesTheConfigAlone(t *testing.T) {
	cfg := &xray.Config{OutboundConfigs: json_util.RawMessage(`[ {"protocol":"freedom"} ]`)}
	if err := Apply(cfg, Choice{Answer: true, Doh: true}); err != nil || string(cfg.OutboundConfigs) != `[ {"protocol":"freedom"} ]` || cfg.DNSConfig != nil {
		t.Fatalf("config changed: %s %s (%v)", cfg.OutboundConfigs, cfg.DNSConfig, err)
	}
}

// resolver answers names from a table: an address, "nx" for a name that does not exist, silence for the rest.
func resolver(t *testing.T, names map[string]string) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &dns.Server{PacketConn: conn, Handler: handler(names)}
	go func() { _ = server.ActivateAndServe() }()
	t.Cleanup(func() { _ = conn.Close() })
	return conn.LocalAddr().String()
}

func handler(names map[string]string) dns.HandlerFunc {
	return func(w dns.ResponseWriter, q *dns.Msg) {
		if m := reply(names, q); m != nil {
			_ = w.WriteMsg(m)
		}
	}
}

func reply(names map[string]string, q *dns.Msg) *dns.Msg {
	name := q.Question[0].Name
	to, ok := names[strings.TrimSuffix(name, ".")]
	if !ok {
		return nil
	}
	m := new(dns.Msg).SetReply(q)
	switch {
	case to == "nx":
		m.Rcode = dns.RcodeNameError
	case q.Question[0].Qtype == dns.TypeA:
		m.Answer = []dns.RR{&dns.A{Hdr: dns.RR_Header{Name: name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 60}, A: net.ParseIP(to)}}
	}
	return m
}

func TestMeasureTellsWhyAResolverCannotBeUsed(t *testing.T) {
	good := resolver(t, map[string]string{"example.com": "93.184.216.34", "www.facebook.com": "157.240.0.35"})
	changed := resolver(t, map[string]string{"example.com": "93.184.216.34", "www.facebook.com": "10.10.34.36"})
	silent := resolver(t, nil)
	web := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dns-query" {
			_, _ = io.WriteString(w, "a block page")
			return
		}
		raw, _ := io.ReadAll(r.Body)
		q := new(dns.Msg)
		if q.Unpack(raw) != nil {
			return
		}
		out, _ := reply(map[string]string{"example.com": "93.184.216.34"}, q).Pack()
		_, _ = w.Write(out)
	}))
	defer web.Close()
	dohTLS = &tls.Config{RootCAs: web.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs}
	t.Cleanup(func() { dohTLS = nil })

	got := Measure(t.Context(), []Provider{
		{Id: "good", Plain: []string{good}, Doh: web.URL + "/dns-query"},
		{Id: "changed", Plain: []string{changed}, Doh: web.URL + "/blocked"},
		{Id: "silent", Plain: []string{silent}},
	})
	for i, want := range []Speed{{Id: "good"}, {Id: "changed", PlainReason: ReasonChanged, DohReason: ReasonClosed}, {Id: "silent", PlainReason: ReasonNoAnswer}} {
		g := got[i]
		if g.Id != want.Id || g.PlainReason != want.PlainReason || g.DohReason != want.DohReason {
			t.Errorf("Measure = %+v, want %+v", g, want)
		}
	}
	if got[0].PlainMs <= 0 || got[0].DohMs <= 0 {
		t.Errorf("a resolver that answers has no speed: %+v", got[0])
	}
}

// Only the forged answer of the network arrives here, so users would open no site at all.
func TestAResolverWithOnlyForgedAnswersCannotBeUsed(t *testing.T) {
	forged := resolver(t, map[string]string{"www.facebook.com": "10.10.34.36"})
	p := Provider{Id: "forged", Plain: []string{forged}}
	if got := Measure(t.Context(), []Provider{p})[0]; got.Answers(p, false) {
		t.Errorf("%+v counts as answering", got)
	}
}
