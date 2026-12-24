package identity

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"testing"
	"time"
)

func TestBothEndsDeriveTheSameCertificateAndItVerifiesForTheTunnelName(t *testing.T) {
	const token = "8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10"
	for _, name := range []string{"203.0.113.10", "cdn.example.com"} {
		cert, key, err := Certificate(token, name)
		if err != nil {
			t.Fatal(err)
		}
		if again, againKey, _ := Certificate(token, name); again != cert || againKey != key {
			t.Fatalf("%s: the two ends derived different certificates", name)
		}
		if other, _, _ := Certificate(token+"x", name); other == cert {
			t.Fatalf("%s: another tunnel got the same certificate", name)
		}
		pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
		if err != nil {
			t.Fatal(err)
		}
		roots := x509.NewCertPool()
		roots.AppendCertsFromPEM([]byte(cert))
		a, b := net.Pipe()
		_ = a.SetDeadline(time.Now().Add(5 * time.Second))
		go func() { _ = tls.Server(b, &tls.Config{Certificates: []tls.Certificate{pair}}).Handshake() }()
		if err := tls.Client(a, &tls.Config{RootCAs: roots, ServerName: name}).Handshake(); err != nil {
			t.Fatalf("%s: the pinned certificate does not verify: %v", name, err)
		}
	}
}
