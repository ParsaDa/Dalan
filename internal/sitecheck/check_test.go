package sitecheck

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestServiceOfTakesTheMostExactName(t *testing.T) {
	for host, want := range map[string]string{
		"play.google.com":                "googleplay",
		"WWW.Google.com.":                "google",
		"gemini.google.com":              "gemini",
		"rr3---sn-x.googlevideo.com":     "youtube",
		"west-midas.codm.activision.com": "codm",
		"notgoogle.com":                  "",
		"149.154.167.51":                 "telegram",
		"[2001:67c:4e8:f002::a]":         "telegram",
		"1.1.1.1":                        "",
	} {
		if got := ServiceOf(host); got != want {
			t.Errorf("ServiceOf(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestCheckTellsHowAServiceFails(t *testing.T) {
	mux := http.NewServeMux()
	site := httptest.NewServer(mux)
	defer site.Close()
	mux.HandleFunc("/ok", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "/app-unavailable-in-region")
		w.WriteHeader(http.StatusFound)
	})
	mux.HandleFunc("/law", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnavailableForLegalReasons) })
	mux.HandleFunc("/json", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"error":{"code":"unsupported_country"}}`))
	})
	mux.HandleFunc("/403", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	mux.HandleFunc("/human", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cf-Mitigated", "challenge")
		w.WriteHeader(http.StatusForbidden)
	})
	mux.HandleFunc("/502", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	mux.HandleFunc("/cut", func(w http.ResponseWriter, _ *http.Request) {
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.(*net.TCPConn).SetLinger(0)
		_ = conn.Close()
	})
	unused, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refusing := unused.Addr().String()
	_ = unused.Close()
	secure := httptest.NewTLSServer(mux)
	defer secure.Close()
	direct := (&net.Dialer{}).DialContext

	for name, tc := range map[string]struct {
		site           Site
		status, reason string
	}{
		"opens":                {Site{targets: []string{site.URL + "/ok"}}, StatusOpen, ""},
		"redirect to a notice": {Site{targets: []string{site.URL + "/moved"}, refusals: []string{"unavailable-in-region"}}, StatusRefused, ReasonCountry},
		"notice in the answer": {Site{targets: []string{site.URL + "/json"}, refusals: []string{"unsupported_country"}}, StatusRefused, ReasonCountry},
		"legal reasons":        {Site{targets: []string{site.URL + "/law"}}, StatusRefused, ReasonCountry},
		"403":                  {Site{targets: []string{site.URL + "/403"}}, StatusRefused, ReasonForbidden},
		"403 to any program":   {Site{targets: []string{site.URL + "/403"}, anyAnswer: true}, StatusOpen, ""},
		"human check":          {Site{targets: []string{site.URL + "/human"}}, StatusOpen, ""},
		"site down":            {Site{targets: []string{site.URL + "/502"}}, StatusClosed, ReasonSiteError},
		"cut off":              {Site{targets: []string{site.URL + "/cut"}}, StatusClosed, ReasonReset},
		"nothing listens":      {Site{targets: []string{refusing}}, StatusClosed, ReasonRefused},
		"foreign certificate":  {Site{targets: []string{secure.URL + "/ok"}}, StatusClosed, ReasonCert},
		"app host fails":       {Site{targets: []string{site.URL + "/ok", refusing}}, StatusPartial, ReasonRefused},
		"site itself fails":    {Site{targets: []string{refusing, site.URL + "/ok"}}, StatusClosed, ReasonRefused},
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(t.Context(), direct, tc.site); got.Status != tc.status || got.Reason != tc.reason {
				t.Errorf("%s %s (%s), want %s %s", got.Status, got.Reason, got.Detail, tc.status, tc.reason)
			}
		})
	}
}

type censored struct{ net.Conn }

func (censored) RemoteAddr() net.Addr { return &net.TCPAddr{IP: net.IPv4(10, 10, 34, 35), Port: 443} }

func TestCheckNamesTheFilterWhenTheNameLeadsToIt(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer page.Close()
	dial := func(ctx context.Context, network, _ string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, strings.TrimPrefix(page.URL, "http://"))
		return censored{conn}, err
	}
	got := check(t.Context(), dial, Site{targets: []string{"http://www.youtube.com/"}})
	if got.Status != StatusClosed || got.Reason != ReasonFiltered {
		t.Fatalf("%s %s, want %s %s", got.Status, got.Reason, StatusClosed, ReasonFiltered)
	}
}

func TestRunStopsWhenItIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	hang := func(ctx context.Context, _, _ string) (net.Conn, error) { <-ctx.Done(); return nil, ctx.Err() }
	finished := make(chan struct{})
	go func() {
		Run(ctx, hang, Catalog, func(r SiteResult) { t.Errorf("reported %s after the stop", r.Id) })
		close(finished)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("the check went on after it was stopped")
	}
}

func TestCustomRefusesWhatIsNotASite(t *testing.T) {
	for _, bad := range []string{"", "localhost", "ftp://a.com", "a b.com", "http://", "https://u:p@a.com"} {
		if _, err := Custom(bad); err == nil {
			t.Errorf("Custom(%q) was accepted", bad)
		}
	}
	site, err := Custom(" Example.com ")
	if err != nil || site.Id != "custom:example.com" || site.targets[0] != "https://example.com/" {
		t.Fatalf("Custom = %+v (%v)", site, err)
	}
}

// A game server speaks a protocol of its own, so asking it for a web page says nothing about whether it opens.
func TestAnAddressWithAPortNeedNotBeAWebPage(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				buf := make([]byte, 64)
				if n, err := conn.Read(buf); err == nil && n > 0 {
					_, _ = conn.Write([]byte("who are you?"))
				}
			}()
		}
	}()
	site, err := Custom(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	dial := (&net.Dialer{}).DialContext
	if got := check(t.Context(), dial, site); got.Status != StatusOpen {
		t.Errorf("a running game server = %+v, want it open", got)
	}
	_ = ln.Close()
	if got := check(t.Context(), dial, site); got.Status != StatusClosed || got.Reason != ReasonRefused {
		t.Errorf("a stopped game server = %+v, want its connection refused", got)
	}
}
