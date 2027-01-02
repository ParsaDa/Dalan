package dalan

import (
	"errors"
	"io"
	"net"
	"net/netip"
	"testing"
)

func TestAProbeTellsWhichServersOfTheCDNLeadToTheTunnel(t *testing.T) {
	e := newEnds(t, 1)
	middle := newCDN(t, e.entry.Listen)
	dead := newCDN(t, freePort(t, "tcp"))
	e.entry.CDN = middle.addr
	start(t, e.entry)
	here := netip.MustParseAddr("127.0.0.1")
	_, closed, _ := net.SplitHostPort(freePort(t, "tcp"))
	for _, load := range []bool{false, true} {
		if p := ProbeCDN(t.Context(), here, middle.addr, e.entry.Secret, load); p.Err != nil || !p.Answers || p.Took <= 0 || p.Loaded != load {
			t.Errorf("a server that leads there, load %v: %+v", load, p)
		}
		if p := ProbeCDN(t.Context(), here, dead.addr, e.entry.Secret, load); !errors.Is(p.Err, errCDNCut) || !p.Answers {
			t.Errorf("a server with nothing behind it: %+v", p)
		}
		if p := ProbeCDN(t.Context(), here, middle.addr, "the secret of another tunnel, as long", load); p.Err == nil || !p.Answers {
			t.Errorf("the server of another tunnel: %+v", p)
		}
		if p := ProbeCDN(t.Context(), here, "cdn.example.com:"+closed, e.entry.Secret, load); p.Err == nil || p.Answers {
			t.Errorf("a silent server: %+v", p)
		}
	}
}

// A filter that freezes a connection after its first KB lets the greeting pass, so only data shows it.
func TestAProbeWithDataFindsAConnectionThatFreezes(t *testing.T) {
	e := newEnds(t, 1)
	middle := newCDN(t, e.entry.Listen)
	e.entry.CDN = middle.addr
	start(t, e.entry)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			up, err := net.Dial("tcp", middle.addr)
			if err != nil {
				return
			}
			t.Cleanup(func() { c.Close(); up.Close() })
			go func() { _, _ = io.CopyN(up, c, 10<<10) }()
			go func() { _, _ = io.Copy(c, up) }()
		}
	}()
	here := netip.MustParseAddr("127.0.0.1")
	if p := ProbeCDN(t.Context(), here, l.Addr().String(), e.entry.Secret, false); p.Err != nil {
		t.Fatalf("the greeting alone did not pass: %+v", p)
	}
	if p := ProbeCDN(t.Context(), here, l.Addr().String(), e.entry.Secret, true); !errors.Is(p.Err, errCDNStops) || !p.Answers || p.Loaded {
		t.Fatalf("with data: %+v", p)
	}
}
