// Package certtest makes certificates and an ACME authority for tests.
package certtest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// CA signs test certificates.
type CA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

// NewCA makes a throwaway authority.
func NewCA(t testing.TB) *CA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{Organization: []string{"Test CA"}},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour * 24 * 3650),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &CA{cert, key}
}

func (ca *CA) sign(pub any, from, to time.Time, names []string) ([]byte, error) {
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		return nil, err
	}
	return x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: serial, NotBefore: from, NotAfter: to, DNSNames: names,
	}, ca.cert, pub, ca.key)
}

// Pair issues a PEM certificate and key for the names.
func (ca *CA) Pair(t testing.TB, from, to time.Time, names ...string) (certPEM, keyPEM string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := ca.sign(key.Public(), from, to, names)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
}

// ACME is an authority that really fetches the HTTP-01 answer, from the address it is given.
type ACME struct {
	*httptest.Server
	CA *CA

	mu       sync.Mutex
	checkAt  string
	domains  []string
	proved   map[string]bool
	refused  map[string]string
	chain    []byte
	Contacts []string
}

// NewACME starts an authority that checks every domain by connecting to checkAt.
func NewACME(t testing.TB, checkAt string) *ACME {
	t.Helper()
	a := &ACME{CA: NewCA(t), checkAt: checkAt, proved: map[string]bool{}, refused: map[string]string{}}
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, code int, body any) {
		w.Header().Set("Replay-Nonce", fmt.Sprint(time.Now().UnixNano()))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body)
	}
	mux.HandleFunc("/dir", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, 200, map[string]string{
			"newNonce": a.URL + "/nonce", "newAccount": a.URL + "/account", "newOrder": a.URL + "/order",
			"revokeCert": a.URL + "/revoke", "keyChange": a.URL + "/key",
		})
	})
	mux.HandleFunc("/nonce", func(w http.ResponseWriter, _ *http.Request) { reply(w, 200, nil) })
	mux.HandleFunc("/account", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Contact []string }
		payload(r, &body)
		a.mu.Lock()
		a.Contacts = body.Contact
		a.mu.Unlock()
		w.Header().Set("Location", a.URL+"/account/1")
		reply(w, 201, map[string]any{"status": "valid"})
	})
	order := func() map[string]any {
		status := "ready"
		authz := []string{}
		for i, d := range a.domains {
			authz = append(authz, fmt.Sprintf("%s/authz/%d", a.URL, i))
			if a.refused[d] != "" {
				status = "invalid"
			} else if !a.proved[d] && status == "ready" {
				status = "pending"
			}
		}
		out := map[string]any{"status": status, "authorizations": authz, "finalize": a.URL + "/finalize"}
		if a.chain != nil {
			out["status"], out["certificate"] = "valid", a.URL+"/cert"
		}
		return out
	}
	mux.HandleFunc("/order", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Identifiers []struct{ Value string }
		}
		payload(r, &body)
		a.mu.Lock()
		defer a.mu.Unlock()
		a.domains, a.chain, a.proved, a.refused = nil, nil, map[string]bool{}, map[string]string{}
		for _, id := range body.Identifiers {
			a.domains = append(a.domains, id.Value)
		}
		w.Header().Set("Location", a.URL+"/order/1")
		reply(w, 201, order())
	})
	mux.HandleFunc("/order/1", func(w http.ResponseWriter, _ *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		w.Header().Set("Location", a.URL+"/order/1")
		reply(w, 200, order())
	})
	authz := func(i int) map[string]any {
		d := a.domains[i]
		status := "pending"
		challenge := map[string]any{"type": "http-01", "url": fmt.Sprintf("%s/challenge/%d", a.URL, i), "token": fmt.Sprintf("token-%d", i)}
		if a.proved[d] {
			status = "valid"
		} else if a.refused[d] != "" {
			status = "invalid"
			challenge["error"] = map[string]any{"type": "urn:ietf:params:acme:error:unauthorized", "detail": a.refused[d]}
		}
		challenge["status"] = status
		return map[string]any{"status": status, "identifier": map[string]string{"type": "dns", "value": d}, "challenges": []any{challenge}}
	}
	mux.HandleFunc("/authz/{i}", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		reply(w, 200, authz(index(r)))
	})
	mux.HandleFunc("/challenge/{i}", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		i := index(r)
		if why := a.check(a.domains[i], fmt.Sprintf("token-%d", i)); why == "" {
			a.proved[a.domains[i]] = true
		} else {
			a.refused[a.domains[i]] = why
		}
		reply(w, 200, authz(i)["challenges"].([]any)[0])
	})
	mux.HandleFunc("/finalize", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Csr string }
		payload(r, &body)
		a.mu.Lock()
		defer a.mu.Unlock()
		der, _ := base64.RawURLEncoding.DecodeString(body.Csr)
		csr, err := x509.ParseCertificateRequest(der)
		if err != nil || !slices.Equal(csr.DNSNames, a.domains) || order()["status"] != "ready" {
			reply(w, 403, map[string]string{"type": "urn:ietf:params:acme:error:badCSR", "detail": "bad order"})
			return
		}
		a.chain, err = a.CA.sign(csr.PublicKey, time.Now().Add(-time.Hour), time.Now().Add(90*24*time.Hour), csr.DNSNames)
		if err != nil {
			reply(w, 500, map[string]string{"detail": err.Error()})
			return
		}
		w.Header().Set("Location", a.URL+"/order/1")
		reply(w, 200, order())
	})
	mux.HandleFunc("/cert", func(w http.ResponseWriter, _ *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		w.Header().Set("Content-Type", "application/pem-certificate-chain")
		_ = pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: a.chain})
		_ = pem.Encode(w, &pem.Block{Type: "CERTIFICATE", Bytes: a.CA.cert.Raw})
	})
	a.Server = httptest.NewServer(mux)
	t.Cleanup(a.Close)
	return a
}

// check asks the server under test for the key authorization, the way a real authority does.
func (a *ACME) check(domain, token string) string {
	client := &http.Client{Timeout: 5 * time.Second}
	req, _ := http.NewRequest(http.MethodGet, "http://"+a.checkAt+"/.well-known/acme-challenge/"+token, nil) //nolint:noctx // bounded by the client timeout
	req.Host = domain
	res, err := client.Do(req)
	if err != nil {
		return "Timeout during connect (likely firewall problem)"
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(string(body), token+".") {
		return fmt.Sprintf("Invalid response from http://%s: %d", domain, res.StatusCode)
	}
	return ""
}

func index(r *http.Request) (i int) {
	_, _ = fmt.Sscan(r.PathValue("i"), &i)
	return i
}

func payload(r *http.Request, into any) {
	var jws struct{ Payload string }
	_ = json.NewDecoder(r.Body).Decode(&jws)
	raw, _ := base64.RawURLEncoding.DecodeString(jws.Payload)
	_ = json.Unmarshal(raw, into)
}

// FreeAddr finds a loopback address nothing listens on.
func FreeAddr(t testing.TB) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // a local probe that never blocks
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}
