package cdnscan

import (
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestASiteIsAskedForBehindEachServer(t *testing.T) {
	hold := make(chan struct{})
	status, freezes := http.StatusNotFound, false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if freezes {
			<-hold
			return
		}
		got, _ := io.Copy(io.Discard, r.Body)
		if want := map[string]int64{http.MethodGet: 0, http.MethodPost: loadSize}[r.Method]; r.Host != "example.com" || got != want {
			status = http.StatusTeapot
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	defer close(hold)
	_, SitePort, _ = net.SplitHostPort(srv.Listener.Addr().String())
	siteRoots = x509.NewCertPool()
	siteRoots.AddCert(srv.Certificate())
	t.Cleanup(func() { SitePort, siteRoots, siteWait = httpsPort, nil, 10*time.Second })
	here := netip.MustParseAddr("127.0.0.1")
	ask := func(a netip.Addr, domain string, load bool, state, says string) {
		t.Helper()
		got := CheckSite(t.Context(), a, domain, load)
		if got.State != state || !strings.Contains(got.Error, says) || got.Address != a.String() || (got.LatencyMs > 0) != (state == Works) || got.Loaded != (load && state == Works && domain != "") {
			t.Errorf("%q gave %+v, want %s", domain, got, state)
		}
	}
	ask(here, "example.com", false, Works, "")
	ask(here, "example.com", true, Works, "")
	ask(here, "", true, Works, "")
	ask(here, "elsewhere.test", false, Answers, "does not know elsewhere.test")
	status = http.StatusBadGateway
	ask(here, "example.com", false, Answers, "502")
	freezes, siteWait = true, 300*time.Millisecond
	ask(here, "example.com", true, Answers, "data does not get through")
	ask(netip.MustParseAddr("127.0.0.9"), "example.com", false, Silent, "refused")
}
