package certstore_test

import (
	"crypto/tls"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/certstore"
	"github.com/mhsanaei/3x-ui/v3/internal/certstore/certtest"
)

const day = 24 * time.Hour

func writePair(t *testing.T, dir, certPEM, keyPEM string) certstore.Source {
	t.Helper()
	src := certstore.Source{CertFile: filepath.Join(dir, "c.pem"), KeyFile: filepath.Join(dir, "k.pem")}
	for path, content := range map[string]string{src.CertFile: certPEM, src.KeyFile: keyPEM} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return src
}

// servedDays connects with the SNI and tells the served certificate by its days left.
func servedDays(t *testing.T, conf *tls.Config, sni string) int {
	t.Helper()
	cert, err := conf.GetCertificate(&tls.ClientHelloInfo{ServerName: sni})
	if err != nil {
		t.Fatal(err)
	}
	return int(time.Until(cert.Leaf.NotAfter).Round(day) / day)
}

func TestListenerPicksTheCertificateOfTheRequestedDomain(t *testing.T) {
	ca, now := certtest.NewCA(t), time.Now()
	pair := func(from, days int, names ...string) certstore.Source {
		c, k := ca.Pair(t, now.Add(time.Duration(from)*day), now.Add(time.Duration(days)*day), names...)
		return writePair(t, t.TempDir(), c, k)
	}
	panel := pair(-1, 10, "panel.example.com")
	certstore.Publish([]certstore.Source{
		pair(-1, 20, "cdn.example.net"), pair(-1, 30, "cdn.example.net", "*.wild.example.net"),
		pair(-9, -1, "old.example.net"), pair(-1, 40, "panel.example.com"),
	})
	t.Cleanup(func() { certstore.Publish(nil) })
	conf, err := certstore.ServerConfig(panel.CertFile, panel.KeyFile)
	if err != nil {
		t.Fatal(err)
	}
	for sni, want := range map[string]int{
		"panel.example.com":  10, // the admin's own choice wins while it covers the name
		"cdn.example.net":    30, // the one that lives longest
		"a.wild.example.net": 30,
		"old.example.net":    10, // an expired one is never offered
		"unknown.example":    10,
		"":                   10,
	} {
		if got := servedDays(t, conf, sni); got != want {
			t.Errorf("SNI %q got the certificate with %d days left, want %d", sni, got, want)
		}
	}
}

func TestListenerTakesARenewedPairAndSurvivesAHalfWrittenOne(t *testing.T) {
	ca, now := certtest.NewCA(t), time.Now()
	dir := t.TempDir()
	c, k := ca.Pair(t, now.Add(-day), now.Add(10*day), "a.example.com")
	src := writePair(t, dir, c, k)
	conf, err := certstore.ServerConfig(src.CertFile, src.KeyFile)
	if err != nil {
		t.Fatal(err)
	}
	later := func(path string, after time.Duration) {
		if err := os.Chtimes(path, now.Add(after), now.Add(after)); err != nil {
			t.Fatal(err)
		}
	}
	c, k = ca.Pair(t, now.Add(-day), now.Add(90*day), "a.example.com")
	if err := os.WriteFile(src.CertFile, []byte(c), 0o600); err != nil {
		t.Fatal(err)
	}
	later(src.CertFile, time.Minute)
	if got := servedDays(t, conf, "a.example.com"); got != 10 {
		t.Fatalf("with only the certificate replaced, served %d days, want the old pair (10)", got)
	}
	if err := os.WriteFile(src.KeyFile, []byte(k), 0o600); err != nil {
		t.Fatal(err)
	}
	later(src.KeyFile, 2*time.Minute)
	if got := servedDays(t, conf, "a.example.com"); got != 90 {
		t.Fatalf("after the renewal, served %d days, want 90", got)
	}
}

func TestIssueProvesEveryDomainAndReturnsAUsablePair(t *testing.T) {
	addr := certtest.FreeAddr(t)
	ca := certtest.NewACME(t, addr)
	key, err := certstore.NewAccountKey()
	if err != nil {
		t.Fatal(err)
	}
	authority := certstore.Authority{Directory: ca.URL + "/dir", Listen: addr}
	domains := []string{"a.example.com", "b.example.com"}
	certPEM, keyPEM, err := authority.Issue(t.Context(), key, "me@example.com", domains)
	if err != nil {
		t.Fatal(err)
	}
	info, err := certstore.Inspect([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(info.Domains, domains) || info.Issuer != "Test CA" || strings.Count(certPEM, "BEGIN CERTIFICATE") != 2 {
		t.Fatalf("got %+v and %d certificates, want both domains with the full chain", info, strings.Count(certPEM, "BEGIN CERTIFICATE"))
	}
	if !slices.Equal(ca.Contacts, []string{"mailto:me@example.com"}) {
		t.Fatalf("contacts = %v", ca.Contacts)
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatalf("the challenge port stayed open after the issue: %v", err)
	}
	l.Close()
}

func TestIssueSaysWhyItFailed(t *testing.T) {
	key, err := certstore.NewAccountKey()
	if err != nil {
		t.Fatal(err)
	}
	listen := certtest.FreeAddr(t)
	ca := certtest.NewACME(t, "127.0.0.1:1") // the domain points at another address; a free port could go to the CA itself
	authority := certstore.Authority{Directory: ca.URL + "/dir", Listen: listen}
	_, _, err = authority.Issue(t.Context(), key, "", []string{"a.example.com"})
	if err == nil || err.Error() != "a.example.com: Timeout during connect (likely firewall problem)" {
		t.Fatalf("err = %v, want the authority's own reason with the domain", err)
	}

	l, err := net.Listen("tcp", listen)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, _, err = authority.Issue(t.Context(), key, "", []string{"a.example.com"}); !errors.Is(err, certstore.ErrPortBusy) {
		t.Fatalf("err = %v, want ErrPortBusy", err)
	}
}

func TestNormalizeDomains(t *testing.T) {
	got, err := certstore.NormalizeDomains([]string{" Example.COM. ", "", "example.com", "b.example.com"})
	if err != nil || !reflect.DeepEqual(got, []string{"example.com", "b.example.com"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	for name, want := range map[string]string{
		"*.example.com":       "wildcard",
		"192.0.2.1":           "is not a domain name",
		"localhost":           "is not a domain name",
		"https://example.com": "is not a domain name",
		"a..example.com":      "is not a domain name",
		"":                    "at least one",
	} {
		if _, err := certstore.NormalizeDomains([]string{name}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err = %v, want %q", name, err, want)
		}
	}
}

func TestHoldsOnlyPathsInsideTheStore(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	inside, _ := certstore.Files("example.com-abc")
	for path, want := range map[string]bool{
		inside: true, certstore.Dir(): false, certstore.Dir() + "-other/x.pem": false,
		filepath.Join(certstore.Dir(), "..", "x.pem"): false, "": false,
	} {
		if got := certstore.Holds(path); got != want {
			t.Errorf("Holds(%q) = %v, want %v", path, got, want)
		}
	}
}
