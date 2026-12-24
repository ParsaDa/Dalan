// Package identity derives the keys and certificates of a tunnel from the secret both ends already share.
package identity

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"strconv"
	"time"
)

// Derive gives both ends the same secret for one purpose, so the setup link never has to carry it.
func Derive(token, purpose string, size int) []byte {
	out, err := hkdf.Key(sha256.New, []byte(token), []byte("dalan-tunnel"), purpose, size)
	if err != nil {
		panic(err) // the size is a constant far below HKDF's limit
	}
	return out
}

// repeatableSigner drops the random source, which makes ECDSA signatures (RFC 6979) and the certificate repeatable.
type repeatableSigner struct{ key *ecdsa.PrivateKey }

func (s repeatableSigner) Public() crypto.PublicKey { return s.key.Public() }

func (s repeatableSigner) Sign(_ io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	return s.key.Sign(nil, digest, opts)
}

// Certificate makes the certificate of a tunnel from its token: both ends get the same bytes, so the
// dialling end can pin it without the link carrying it.
func Certificate(token, name string) (certPEM, keyPEM string, err error) {
	curve := elliptic.P256()
	var key *ecdsa.PrivateKey
	for i := 0; key == nil; i++ {
		key, err = ecdsa.ParseRawPrivateKey(curve, Derive(token, "tls-key-"+strconv.Itoa(i), 32))
		if err != nil && i > 8 {
			return "", "", err
		}
	}
	id := sha256.Sum256(Derive(token, "tls-key-id", 32))
	template := &x509.Certificate{
		SerialNumber: new(big.Int).SetBytes(Derive(token, "tls-serial", 15)),
		Subject:      pkix.Name{CommonName: name},
		SubjectKeyId: id[:20],
		NotBefore:    time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2049, 12, 31, 0, 0, 0, 0, time.UTC),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IsCA:         true, BasicConstraintsValid: true,
	}
	if ip := net.ParseIP(name); ip != nil {
		template.IPAddresses = []net.IP{ip}
	} else {
		template.DNSNames = []string{name}
	}
	der, err := x509.CreateCertificate(nil, template, template, key.Public(), repeatableSigner{key})
	if err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", err
	}
	encode := func(kind string, raw []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: raw}))
	}
	return encode("CERTIFICATE", der), encode("PRIVATE KEY", keyDER), nil
}
