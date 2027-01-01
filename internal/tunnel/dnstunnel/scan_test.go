package dnstunnel

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestReadResolversTakesAnyKindOfList(t *testing.T) {
	text := "\ufeff# my list\r\n178.22.122.100\r\n10.202.10.10:5353, 9.9.9.9 # quad\n" +
		"ip,country,ms\n185.51.200.2,IR,41\n[\"185.55.226.26\",\"[2620:fe::fe]:53\"]\n" +
		"10.0.0.0/30\n127.0.0.1\n178.22.122.100:53\nnot a resolver 1.2.3\n"
	got, err := ReadResolvers(text)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"178.22.122.100:53", "10.202.10.10:5353", "9.9.9.9:53", "185.51.200.2:53", "185.55.226.26:53", "[2620:fe::fe]:53",
		"10.0.0.0:53", "10.0.0.1:53", "10.0.0.2:53", "10.0.0.3:53",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("read %q\nwant %q", got, want)
	}
	if _, err := ReadResolvers("hello, world"); err == nil || !strings.Contains(err.Error(), "no address") {
		t.Fatalf("a list without addresses gave %v", err)
	}
	if _, err := ReadResolvers("10.0.0.0/8"); err == nil || !strings.Contains(err.Error(), "100000") {
		t.Fatalf("a list that is too long gave %v", err)
	}
}

func scanExit(t *testing.T) string {
	t.Helper()
	conf := Config{
		Name: "t", Secret: testSecret, VayDomain: "v.example.com", Relay: relayThatAnswers(t),
		Listen: freeAddr(t, "udp"), Status: filepath.Join(t.TempDir(), "exit"),
	}
	hub := newHub(context.Background(), quick)
	t.Cleanup(hub.close)
	hub.apply(map[string]Config{"t": conf})
	waitFor(t, 5*time.Second, "the exit", func() bool { s, err := ReadStatus(conf.Status); return err == nil && s.Problem == "" })
	return conf.Listen
}

func TestScanKeepsTheGoodOnesBestFirst(t *testing.T) {
	exit := scanExit(t)
	slow := newResolver(t, exit, func(*dns.Msg) bool { time.Sleep(60 * time.Millisecond); return true })
	good := newResolver(t, exit, everything)
	silent := newResolver(t, exit, func(*dns.Msg) bool { return false })
	noTXT := newResolver(t, exit, func(m *dns.Msg) bool { return m.Question[0].Qtype != dns.TypeTXT })
	var asked atomic.Int32
	dies := newResolver(t, exit, func(*dns.Msg) bool { return asked.Add(1) <= 4 })
	wrong := newResolver(t, newResolver(t, exit, func(*dns.Msg) bool { return false }).addr, everything)

	var last ScanProgress
	got := Scan(context.Background(), []string{slow.addr, silent.addr, good.addr, dies.addr, noTXT.addr, wrong.addr},
		testSecret, "v.example.com", nil, func(p ScanProgress) { last = p })
	var addrs []string
	records := map[string]string{}
	for _, r := range got {
		addrs, records[r.Addr] = append(addrs, r.Addr), r.Record
	}
	if len(addrs) != 3 || addrs[2] != slow.addr || !slices.Contains(addrs, good.addr) || !slices.Contains(addrs, noTXT.addr) {
		t.Fatalf("kept %v, want the good ones with the slow one %s last", got, slow.addr)
	}
	if records[noTXT.addr] != "https" || records[good.addr] != "txt" {
		t.Fatalf("records = %v", records)
	}
	if want := (ScanProgress{Done: 6, Total: 6, Found: 4}); last != want {
		t.Fatalf("progress ended at %+v, want %+v", last, want)
	}
}

func TestScanCanFinishEarlyWithWhatItFound(t *testing.T) {
	good := newResolver(t, scanExit(t), everything)
	addrs := []string{good.addr}
	for range 5000 { // 100 seconds of silent ones
		addrs = append(addrs, "127.0.0.1:9")
	}
	enough := make(chan struct{})
	var once atomic.Bool
	begin := time.Now()
	got := Scan(context.Background(), addrs, testSecret, "v.example.com", enough, func(p ScanProgress) {
		if p.Found == 1 && once.CompareAndSwap(false, true) {
			close(enough)
		}
	})
	if len(got) != 1 || got[0].Addr != good.addr || time.Since(begin) > 30*time.Second {
		t.Fatalf("after %v: %v", time.Since(begin), got)
	}
}
