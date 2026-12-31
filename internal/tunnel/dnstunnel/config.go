// Package dnstunnel carries a relay of Xray inside DNS queries, for the days when nothing else gets through.
// It is run as `x-ui dnstunnel <file>`: the exit answers on port 53 for its domains, and the entry asks
// through ordinary resolvers with two engines side by side, MasterDNS and VayDNS.
package dnstunnel

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strings"
)

// The engines as options and the status name them.
const (
	EngineMaster = "master"
	EngineVay    = "vay"
)

// Config is one end of one tunnel. An engine without a domain is off.
type Config struct {
	Name         string `json:"name"`
	Entry        bool   `json:"entry"`
	Secret       string `json:"secret"`
	MasterDomain string `json:"masterDomain,omitempty"`
	VayDomain    string `json:"vayDomain,omitempty"`
	// Relay is the loopback address the entry listens at and the exit delivers to.
	Relay string `json:"relay"`
	// Listen is where the exit answers DNS; empty means port 53 of every address.
	Listen string `json:"listen,omitempty"`
	// Resolvers are the operator's own, tried before the built-in list. OnlyOwn leaves the built-in list out.
	Resolvers []string `json:"resolvers,omitempty"`
	OnlyOwn   bool     `json:"onlyOwn,omitempty"`
	Status    string   `json:"status,omitempty"`
	// Known keeps the resolvers that worked, so that a restart need not search again.
	Known string `json:"known,omitempty"`
}

// File holds every tunnel of a server by its file name.
type File struct {
	Tunnels map[string]Config `json:"tunnels"`
}

// maxDomain leaves room for data in a name: many resolvers drop names of more than 101 bytes.
const maxDomain = 40

var domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{1,62}$`)

// CleanDomain gives a domain as it is compared, or says what is wrong with it.
func CleanDomain(domain string) (string, error) {
	d := strings.ToLower(strings.Trim(strings.TrimSpace(domain), "."))
	switch {
	case !domainRe.MatchString(d):
		return "", fmt.Errorf("%q is not a domain name such as m.example.com", domain)
	case len(d) > maxDomain:
		return "", fmt.Errorf("%q is too long: a DNS tunnel needs a name of %d characters at most, and a shorter one is faster", domain, maxDomain)
	}
	return d, nil
}

// CleanResolver gives the address of a resolver with its port.
func CleanResolver(s string) (string, error) {
	s = strings.TrimSpace(s)
	if ip, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		return netip.AddrPortFrom(ip.Unmap(), 53).String(), nil
	}
	ap, err := netip.ParseAddrPort(s)
	if err != nil || ap.Port() == 0 {
		return "", fmt.Errorf("%q is not the address of a resolver, such as 9.9.9.9 or 9.9.9.9:53", s)
	}
	return ap.String(), nil
}

func (c Config) Validate() error {
	if len(c.Secret) < 16 {
		return errors.New("the tunnel has no shared secret")
	}
	if c.MasterDomain == "" && c.VayDomain == "" {
		return errors.New("a DNS tunnel needs a domain for at least one of its engines")
	}
	for _, d := range []string{c.MasterDomain, c.VayDomain} {
		if d == "" {
			continue
		}
		if clean, err := CleanDomain(d); err != nil {
			return err
		} else if clean != d {
			return fmt.Errorf("the domain %q has to be written as %q", d, clean)
		}
	}
	if m, v := c.MasterDomain, c.VayDomain; m != "" && v != "" && (inside(m, v) || inside(v, m)) {
		return errors.New("the two engines need different domains, neither below the other")
	}
	if _, _, err := net.SplitHostPort(c.Relay); err != nil {
		return fmt.Errorf("relay address %q: %w", c.Relay, err)
	}
	for _, r := range c.Resolvers {
		if _, err := CleanResolver(r); err != nil {
			return err
		}
	}
	return nil
}

func (c Config) domains() []string {
	var out []string
	for _, d := range []string{c.VayDomain, c.MasterDomain} {
		if d != "" {
			out = append(out, d)
		}
	}
	return out
}

// inside reports whether name is domain or below it.
func inside(name, domain string) bool {
	return name == domain || strings.HasSuffix(name, "."+domain)
}

// derive gives a key of its own to every use of the shared secret.
func derive(secret, use string) []byte {
	sum := sha256.Sum256([]byte("dalan dns tunnel " + use + "\x00" + secret))
	return sum[:]
}

// masterKey has the 32 characters that the cheapest method of MasterDNS needs; Noise beneath it does the hiding.
func masterKey(secret string) string { return hex.EncodeToString(derive(secret, "master"))[:32] }
