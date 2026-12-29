package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// The program starts itself as the Dalan engine, so the test binary has to play that part too.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "dalan" {
		if err := do(context.Background(), os.Args[1:]); err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func testPlan(t *testing.T) Plan {
	t.Helper()
	p := Plan{
		Iran: "127.0.0.1", Abroad: "127.0.0.1", Port: 27560, UDPPorts: "27600-27700", Domain: "tunnel.example.com",
		Secret: strings.Repeat("s3cret", 4), MaxMB: 20, Engines: allEngines, dir: t.TempDir(),
	}
	if err := p.makeCertificate(t.Context()); err != nil {
		t.Skip("needs openssl:", err)
	}
	return p
}

func TestBothSidesMeetByTheClockAndMeasureTheEngine(t *testing.T) {
	p := testPlan(t)
	at := turn{engine: "dalan-https", round: 1, at: time.Now()}
	ctx, stop := context.WithCancel(t.Context())
	abroad := make(chan error, 1)
	go func() {
		_, err := play(ctx, p, sideAbroad, at)
		abroad <- err
	}()
	r, err := play(ctx, p, sideIran, at)
	stop()
	if err != nil {
		t.Fatal(err)
	}
	if err := <-abroad; err != nil {
		t.Fatal(err)
	}
	if !r.Connected || r.Way != "sending https, receiving https" {
		t.Fatalf("connected %v by %q, log %q; want both directions on https", r.Connected, r.Way, r.Log)
	}
	if r.DownOne <= 0 || r.Down <= 0 || r.Up <= 0 || r.Ping <= 0 || r.NewOK != burst {
		t.Fatalf("result %+v; want every speed above 0 and %d new connections", r, burst)
	}
}

func TestAnEngineThatCannotStartIsReportedWithoutTheSecret(t *testing.T) {
	p := testPlan(t)
	ctx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	p.UDPPorts = "bad " + p.Secret
	r, _ := play(ctx, p, sideAbroad, turn{engine: "dalan-udp", round: 1, at: time.Now()})
	if !strings.Contains(r.Log, "the engine stopped") || strings.Contains(r.Log, p.Secret) {
		t.Fatalf("log %q; want the failure, with the secret taken out", r.Log)
	}
}
