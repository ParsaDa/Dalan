package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dnstunnel"
)

func runScan(t *testing.T, svc *TunnelService, id int, list string) DNSScanState {
	t.Helper()
	if err := svc.StartDNSScan(id, strings.NewReader(list), "normal"); err != nil {
		t.Fatal(err)
	}
	for range 500 {
		if s := svc.DNSScan(); !s.Running {
			return s
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the scan did not end")
	return DNSScanState{}
}

// fakeScan finds the first good addresses of a list; with hold it goes on until it is stopped.
type fakeScan struct {
	list *dnstunnel.Addresses
	good int
	hold bool
}

func (f *fakeScan) Run(ctx context.Context) []dnstunnel.DNSResolver {
	if f.hold {
		<-ctx.Done()
	}
	var out []dnstunnel.DNSResolver
	for i := range f.good {
		out = append(out, dnstunnel.DNSResolver{Addr: f.list.At(uint64(i)).String(), State: dnstunnel.StateMain})
	}
	return out
}

func (f *fakeScan) Progress() dnstunnel.ScanProgress {
	return dnstunnel.ScanProgress{Done: f.list.Total(), Total: f.list.Total(), Found: uint64(f.good), Percent: 97}
}
func (f *fakeScan) Pause(bool) {}
func (f *fakeScan) Finish()    {}

func TestScanGivesTheTunnelTheBestOfAList(t *testing.T) {
	svc, _ := dnsPanel(t)
	made := runSetup(t, svc, DNSSetupRequest{Name: "dns-de", Address: "203.0.113.7", Engine: "both", Domain: "example.com", Inbounds: []string{"in-443"}})
	old := newDNSScan
	t.Cleanup(func() { newDNSScan = old })
	good := 0
	newDNSScan = func(list *dnstunnel.Addresses, _, domain string, _ int) resolverScan {
		if domain != "v.example.com" {
			t.Errorf("asked for %q", domain)
		}
		return &fakeScan{list: list, good: good}
	}
	var list []string
	for i := range 90 {
		list = append(list, fmt.Sprintf("198.51.100.%d", i+1))
	}
	stored := func() []string {
		t.Helper()
		got, err := svc.getDNS(made.TunnelId)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got.RouteInbounds, []string{"in-443"}) {
			t.Fatalf("the scan changed the inbounds to %q", got.RouteInbounds)
		}
		return got.DNSOrDefault().Scanned
	}

	good = 80
	if s := runScan(t, svc, made.TunnelId, strings.Join(list, "\n")); s.Chosen != 64 || s.Done != 90 || s.Found != 80 || s.Percent != 100 || s.Error != "" {
		t.Fatalf("scan ended as %+v", s)
	}
	if got := stored(); len(got) != 64 || got[0] != "198.51.100.1:53" {
		t.Fatalf("stored %q", got)
	}

	good = 0
	if s := runScan(t, svc, made.TunnelId, "192.0.2.1"); s.Chosen != 0 || !strings.Contains(s.Error, "none of these resolvers") {
		t.Fatalf("a scan without a good one ended as %+v", s)
	}
	if got := stored(); len(got) != 64 {
		t.Fatalf("a scan without a good one left %d of the 64 resolvers", len(got))
	}
}

func TestStoppedScanChangesNothingAndLetsAnotherStart(t *testing.T) {
	svc, _ := dnsPanel(t)
	made := runSetup(t, svc, DNSSetupRequest{Name: "dns-de", Address: "203.0.113.7", Engine: "both", Domain: "example.com"})
	old := newDNSScan
	t.Cleanup(func() { newDNSScan = old })
	hold := true
	newDNSScan = func(list *dnstunnel.Addresses, _, _ string, _ int) resolverScan {
		return &fakeScan{list: list, good: 1, hold: hold}
	}
	start := func(pace string) error {
		return svc.StartDNSScan(made.TunnelId, strings.NewReader("192.0.2.1"), pace)
	}
	if err := start("warp"); err == nil || !strings.Contains(err.Error(), "warp") {
		t.Fatalf("an unknown pace gave %v", err)
	}
	if err := start("careful"); err != nil {
		t.Fatal(err)
	}
	if err := start("careful"); !errors.Is(err, errScanRuns) {
		t.Fatalf("a second scan gave %v", err)
	}
	svc.PauseDNSScan(true)
	if s := svc.DNSScan(); !s.Running || !s.Paused || s.Percent != 97 || s.Best == nil {
		t.Fatalf("paused as %+v", s)
	}
	svc.StopDNSScan()
	if s := svc.DNSScan(); s.Running || s.Paused || !s.Stopped || s.Chosen != 0 {
		t.Fatalf("stopped as %+v", s)
	}
	hold = false
	if s := runScan(t, svc, made.TunnelId, "192.0.2.7"); s.Chosen != 1 || s.Stopped {
		t.Fatalf("the next scan ended as %+v", s)
	}
	got, err := svc.getDNS(made.TunnelId)
	if err != nil {
		t.Fatal(err)
	}
	if scanned := got.DNSOrDefault().Scanned; !slices.Equal(scanned, []string{"192.0.2.7:53"}) {
		t.Fatalf("stored %q", scanned)
	}
}
