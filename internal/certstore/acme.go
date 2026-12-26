package certstore

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/acme"

	"github.com/mhsanaei/3x-ui/v3/internal/portcheck"
	"github.com/mhsanaei/3x-ui/v3/internal/web/network"
)

// ErrPortBusy means another program holds the port the authority connects to.
var ErrPortBusy = errors.New("the challenge port is already in use on this server")

// MaxDomains keeps one request inside the authority's limit of names per certificate.
const MaxDomains = 100

// Authority says where certificates come from and where its check of the domain is answered.
type Authority struct {
	Directory  string
	Listen     string
	HTTPClient *http.Client
}

// LetsEncrypt checks a domain by connecting to it on port 80.
var LetsEncrypt = Authority{Directory: acme.LetsEncryptURL, Listen: ":80"}

var hostLabel = regexp.MustCompile(`^[a-z0-9_]([a-z0-9-]{0,61}[a-z0-9])?$`)

// NormalizeDomains lower-cases and de-duplicates the names, and refuses what an HTTP check cannot prove.
func NormalizeDomains(names []string) ([]string, error) {
	var out []string
	for _, name := range names {
		name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
		if name == "" || slices.Contains(out, name) {
			continue
		}
		if strings.HasPrefix(name, "*.") {
			return nil, fmt.Errorf("%s: a wildcard certificate cannot be issued over port 80; get it from your DNS provider and upload it", name)
		}
		labels := strings.Split(name, ".")
		if net.ParseIP(name) != nil || len(labels) < 2 || len(name) > 253 ||
			slices.ContainsFunc(labels, func(l string) bool { return !hostLabel.MatchString(l) }) {
			return nil, fmt.Errorf("%q is not a domain name", name)
		}
		out = append(out, name)
	}
	if len(out) == 0 {
		return nil, errors.New("enter at least one domain name")
	}
	if len(out) > MaxDomains {
		return nil, fmt.Errorf("one certificate can carry at most %d domains", MaxDomains)
	}
	return out, nil
}

// NewAccountKey makes the key that identifies this panel to the authority.
func NewAccountKey() (string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	return encodeKey(key)
}

func encodeKey(key *ecdsa.PrivateKey) (string, error) {
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), nil
}

func decodeKey(text string) (crypto.Signer, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return nil, errors.New("the ACME account key is not valid PEM")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, errors.New("the ACME account key cannot sign")
	}
	return signer, nil
}

// challenges answers the authority's requests while an order is open, and nothing else.
type challenges struct {
	mu      sync.Mutex
	answers map[string]string
}

func (c *challenges) set(path, answer string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.answers[path] = answer
}

func (c *challenges) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	answer, ok := c.answers[r.URL.Path]
	c.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write([]byte(answer))
}

// Issue proves control of the domains and returns a new certificate chain with its key.
func (a Authority) Issue(ctx context.Context, accountKey, email string, domains []string) (certPEM, keyPEM string, err error) {
	signer, err := decodeKey(accountKey)
	if err != nil {
		return "", "", err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", a.Listen)
	if errors.Is(err, syscall.EADDRINUSE) {
		_, port, _ := net.SplitHostPort(a.Listen)
		number, _ := strconv.Atoi(port)
		return "", "", fmt.Errorf("%w: %w", ErrPortBusy, portcheck.Explain(err, portcheck.NetworkTCP, number))
	}
	if err != nil {
		return "", "", fmt.Errorf("listen for the domain check: %w", err)
	}
	answers := &challenges{answers: map[string]string{}}
	server := &http.Server{Handler: answers, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second}
	go network.ServeHTTP(server, listener, "certificate check")
	defer server.Close()

	client := &acme.Client{Key: signer, DirectoryURL: a.Directory, HTTPClient: a.HTTPClient, UserAgent: "dalan"}
	account := &acme.Account{}
	if email = strings.TrimSpace(email); email != "" {
		account.Contact = []string{"mailto:" + email}
	}
	if _, err := client.Register(ctx, account, acme.AcceptTOS); err != nil && !errors.Is(err, acme.ErrAccountAlreadyExists) {
		return "", "", fmt.Errorf("register with the certificate authority: %w", err)
	}
	order, err := client.AuthorizeOrder(ctx, acme.DomainIDs(domains...))
	if err != nil {
		return "", "", fmt.Errorf("order the certificate: %w", err)
	}
	for _, url := range order.AuthzURLs {
		if err := prove(ctx, client, url, answers); err != nil {
			return "", "", err
		}
	}
	if order, err = client.WaitOrder(ctx, order.URI); err != nil {
		return "", "", fmt.Errorf("the certificate authority did not accept the order: %w", err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{DNSNames: domains}, key)
	if err != nil {
		return "", "", err
	}
	chain, _, err := client.CreateOrderCert(ctx, order.FinalizeURL, csr, true)
	if err != nil {
		return "", "", fmt.Errorf("collect the certificate: %w", err)
	}
	var out strings.Builder
	for _, der := range chain {
		_ = pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	}
	if keyPEM, err = encodeKey(key); err != nil {
		return "", "", err
	}
	return out.String(), keyPEM, nil
}

func prove(ctx context.Context, client *acme.Client, url string, answers *challenges) error {
	authz, err := client.GetAuthorization(ctx, url)
	if err != nil {
		return err
	}
	if authz.Status == acme.StatusValid {
		return nil
	}
	domain := authz.Identifier.Value
	i := slices.IndexFunc(authz.Challenges, func(c *acme.Challenge) bool { return c.Type == "http-01" })
	if i < 0 {
		return fmt.Errorf("%s: the certificate authority offers no check over port 80", domain)
	}
	answer, err := client.HTTP01ChallengeResponse(authz.Challenges[i].Token)
	if err != nil {
		return err
	}
	answers.set(client.HTTP01ChallengePath(authz.Challenges[i].Token), answer)
	if _, err := client.Accept(ctx, authz.Challenges[i]); err != nil {
		return fmt.Errorf("%s: %w", domain, err)
	}
	if _, err := client.WaitAuthorization(ctx, url); err != nil {
		return fmt.Errorf("%s: %w", domain, plainReason(err))
	}
	return nil
}

// plainReason keeps the authority's own sentence and drops the library's wrapping around it.
func plainReason(err error) error {
	var refused *acme.AuthorizationError
	if errors.As(err, &refused) {
		for _, e := range refused.Errors {
			var problem *acme.Error
			if errors.As(e, &problem) && problem.Detail != "" {
				return errors.New(problem.Detail)
			}
		}
	}
	return err
}
