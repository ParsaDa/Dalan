package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dnstunnel"
)

func runScan(t *testing.T, svc *TunnelService, id int, list string) DNSScanState {
	t.Helper()
	if err := svc.StartDNSScan(id, list); err != nil {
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

func TestScanGivesTheTunnelTheBestOfAList(t *testing.T) {
	svc, _ := dnsPanel(t)
	made := runSetup(t, svc, DNSSetupRequest{Name: "dns-de", Address: "203.0.113.7", Engine: "both", Domain: "example.com", Inbounds: []string{"in-443"}})
	old := dnsScanner
	t.Cleanup(func() { dnsScanner = old })
	good := 0
	dnsScanner = func(_ context.Context, addrs []string, _, domain string, _ <-chan struct{}, report func(dnstunnel.ScanProgress)) []dnstunnel.DNSResolver {
		if domain != "v.example.com" {
			t.Errorf("asked for %q", domain)
		}
		report(dnstunnel.ScanProgress{Done: len(addrs), Total: len(addrs), Found: good})
		var out []dnstunnel.DNSResolver
		for _, a := range addrs[:good] {
			out = append(out, dnstunnel.DNSResolver{Addr: a, State: dnstunnel.StateMain})
		}
		return out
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
	if s := runScan(t, svc, made.TunnelId, strings.Join(list, "\n")); s.Chosen != 64 || s.Done != 90 || s.Found != 80 || s.Error != "" {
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
