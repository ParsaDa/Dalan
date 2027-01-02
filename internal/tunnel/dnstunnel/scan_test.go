package dnstunnel

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func readList(t *testing.T, text string) *Addresses {
	t.Helper()
	got, err := ReadAddresses(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestReadAddressesTakesAnyKindOfList(t *testing.T) {
	got := readList(t, "\ufeff# my list\r\n178.22.122.100\r\n10.202.10.10:5353, 9.9.9.9 # quad 1.1.1.1\n"+
		"ip,country,ms\n185.51.200.2,IR,41\n[\"185.55.226.26\",\"[2620:fe::fe]:53\"]\n"+
		"10.0.0.0/30\n10.0.0.2/31\n127.0.0.1\n178.22.122.100:53\nnot a resolver 1.2.3 "+strings.Repeat("x", 300)+"\n10.0.0.4")
	var all []string
	for i := range got.Total() {
		all = append(all, got.At(i).String())
	}
	want := []string{
		"9.9.9.9:53", "10.0.0.0:53", "10.0.0.1:53", "10.0.0.2:53", "10.0.0.3:53", "10.0.0.4:53", "178.22.122.100:53",
		"185.51.200.2:53", "185.55.226.26:53", "[2620:fe::fe]:53", "10.202.10.10:5353",
	}
	if !slices.Equal(all, want) || got.Repeats != 3 {
		t.Fatalf("read %q with %d repeats\nwant %q with 3", all, got.Repeats, want)
	}
	if _, err := ReadAddresses(strings.NewReader("hello, world")); err == nil || !strings.Contains(err.Error(), "no address") {
		t.Fatalf("a list without addresses gave %v", err)
	}
	if _, err := ReadAddresses(strings.NewReader("2001:db8::/64")); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("a network without an end gave %v", err)
	}
}

func TestReadAddressesHasNoLimit(t *testing.T) {
	got := readList(t, "9.9.9.9\n11.0.0.0/8\n11.255.255.255\n12.0.0.0/8")
	if got.Total() != 1+2<<24 || got.Repeats != 1 || len(got.spans) != 2 {
		t.Fatalf("%d addresses, %d repeats in %d spans", got.Total(), got.Repeats, len(got.spans))
	}
	if first, last := got.At(1).String(), got.At(got.Total()-1).String(); first != "11.0.0.0:53" || last != "12.255.255.255:53" {
		t.Fatalf("from %s to %s", first, last)
	}
}

// loopback makes a list of test resolvers, which a file may not hold.
func loopback(addrs ...string) *Addresses {
	out := &Addresses{}
	for _, a := range addrs {
		ap := netip.MustParseAddrPort(a)
		ip := ap.Addr().As16()
		out.spans = append(out.spans, span{hi: binary.BigEndian.Uint64(ip[:]), lo: binary.BigEndian.Uint64(ip[8:]), n: 1, port: ap.Port()})
	}
	out.settle()
	return out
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
	dies := newResolver(t, exit, func(*dns.Msg) bool { return asked.Add(1) <= 2 })
	wrong := newResolver(t, newResolver(t, exit, func(*dns.Msg) bool { return false }).addr, everything)

	scan := NewScan(loopback(slow.addr, silent.addr, good.addr, dies.addr, noTXT.addr, wrong.addr), testSecret, "v.example.com", 100)
	got := scan.Run(context.Background())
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
	p := scan.Progress()
	if p.Done != 6 || p.Total != 6 || p.Alive != 4 || p.Tried != 4 || p.Found != 4 || p.Percent != 100 || p.SecondsLeft != 0 {
		t.Fatalf("progress ended at %+v", p)
	}
	cells := strings.Split(p.Cells, "")
	slices.Sort(cells)
	if got := strings.Join(cells, ""); got != "113444" { // two silent, one that died, three chosen
		t.Fatalf("the map ended as %q", got)
	}
}

func TestScanPausesAndFinishesEarlyWithWhatItFound(t *testing.T) {
	good := newResolver(t, scanExit(t), everything)
	addrs := []string{good.addr}
	for i := range 250 { // 20 a second would take 12 seconds
		addrs = append(addrs, fmt.Sprintf("127.0.0.%d:9", i+1))
	}
	scan := NewScan(loopback(addrs...), testSecret, "v.example.com", 20)
	done := make(chan []DNSResolver, 1)
	go func() { done <- scan.Run(context.Background()) }()
	waitFor(t, 20*time.Second, "the good one", func() bool { return scan.Progress().Found == 1 })
	p := scan.Progress()
	if len(p.Best) != 1 || p.Best[0].Addr != good.addr || p.Measuring || p.Percent >= 90 && p.Done < p.Total/2 {
		t.Fatalf("while it runs: %+v", p)
	}

	scan.Pause(true)
	time.Sleep(probeTimeout + 500*time.Millisecond) // the questions on their way may still end
	before := scan.Progress().Done
	time.Sleep(time.Second)
	if after := scan.Progress().Done; after != before {
		t.Fatalf("a paused scan went on from %d to %d", before, after)
	}

	scan.Finish()
	select {
	case got := <-done:
		if len(got) != 1 || got[0].Addr != good.addr {
			t.Fatalf("finished with %v", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the scan did not finish")
	}
}

func TestSafePaceLeavesRoomInTheFirewallTable(t *testing.T) {
	dir := t.TempDir()
	if got := safePace(dir, 3000); got != 3000 {
		t.Fatalf("without a table the pace is %d", got)
	}
	table := func(limit, used string) int {
		t.Helper()
		for name, v := range map[string]string{"nf_conntrack_max": limit, "nf_conntrack_count": used} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(v+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return safePace(dir, 3000)
	}
	if got := table("65536", "5536"); got != 1000 {
		t.Fatalf("a table with 60000 free gives %d a second, want 1000", got)
	}
	if got := table("65536", "65536"); got != 20 {
		t.Fatalf("a full table gives %d a second, want 20", got)
	}
}
