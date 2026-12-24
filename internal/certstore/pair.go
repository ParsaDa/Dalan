// Package certstore reads, checks and serves the TLS certificates this panel holds, and gets
// new ones from an ACME authority.
package certstore

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
)

const (
	certFileName = "fullchain.pem"
	keyFileName  = "privkey.pem"
)

// Info is what a certificate says about itself.
type Info struct {
	Domains   []string
	Issuer    string
	NotBefore time.Time
	NotAfter  time.Time
}

// Inspect checks that the pair belongs together and can serve a site, and reads its details.
func Inspect(certPEM, keyPEM []byte) (Info, error) {
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return Info{}, fmt.Errorf("the certificate and private key do not form a valid pair: %w", err)
	}
	leaf := pair.Leaf
	if leaf == nil {
		if leaf, err = x509.ParseCertificate(pair.Certificate[0]); err != nil {
			return Info{}, err
		}
	}
	domains := slices.Clone(leaf.DNSNames)
	for _, ip := range leaf.IPAddresses {
		domains = append(domains, ip.String())
	}
	if len(domains) == 0 {
		return Info{}, errors.New("the certificate names no domain")
	}
	issuer := leaf.Issuer.CommonName
	if len(leaf.Issuer.Organization) > 0 {
		issuer = leaf.Issuer.Organization[0]
	}
	return Info{Domains: domains, Issuer: issuer, NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter}, nil
}

// Dir is the folder that holds the pairs the panel wrote out for Xray and the tunnel engines.
func Dir() string { return filepath.Join(config.GetDBFolderPath(), "certs") }

// Files are the paths a pair in folder is written to.
func Files(folder string) (certFile, keyFile string) {
	return filepath.Join(Dir(), folder, certFileName), filepath.Join(Dir(), folder, keyFileName)
}

// Holds says whether path lies inside the store.
func Holds(path string) bool {
	path = strings.TrimSpace(path)
	if path == "" {
		return false
	}
	rel, err := filepath.Rel(Dir(), filepath.Clean(path))
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Write puts the pair on disk, readable by the panel's own user only.
func Write(folder string, certPEM, keyPEM []byte) error {
	certFile, keyFile := Files(folder)
	if err := os.MkdirAll(filepath.Dir(certFile), 0o700); err != nil {
		return err
	}
	if err := replaceFile(keyFile, keyPEM); err != nil {
		return err
	}
	return replaceFile(certFile, certPEM)
}

func replaceFile(path string, content []byte) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == string(content) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".new-*") // CreateTemp makes it 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Remove deletes a pair the panel wrote.
func Remove(folder string) error {
	if folder == "" || folder != filepath.Base(folder) || strings.HasPrefix(folder, ".") {
		return fmt.Errorf("invalid certificate folder %q", folder)
	}
	return os.RemoveAll(filepath.Join(Dir(), folder))
}
