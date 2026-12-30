// Package dnspick is the DNS a server uses for its users: the known resolvers, how fast each answers from
// here, and the part of the Xray config that makes a chosen one answer.
package dnspick

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

const (
	KindNone     = "none"
	KindSecurity = "security"
	KindAds      = "ads"
	KindFamily   = "family"
	// KindOwn is an address the admin typed; what it filters is not known.
	KindOwn = "own"
)

// Provider is a public resolver with its addresses as its owner publishes them.
type Provider struct {
	Id    string   `json:"id" example:"cloudflare"`
	Name  string   `json:"name" example:"Cloudflare"`
	Kind  string   `json:"kind" example:"none"`
	Plain []string `json:"plain" example:"[\"1.1.1.1\",\"1.0.0.1\"]"`
	Doh   string   `json:"doh" example:"https://cloudflare-dns.com/dns-query"`
}

// Catalog was checked against the owners' pages and adguard-dns.io/kb/general/dns-providers on 2026-12-30.
var Catalog = []Provider{
	{"cloudflare", "Cloudflare", KindNone, []string{"1.1.1.1", "1.0.0.1"}, "https://cloudflare-dns.com/dns-query"},
	{"google", "Google", KindNone, []string{"8.8.8.8", "8.8.4.4"}, "https://dns.google/dns-query"},
	{"opendns", "OpenDNS", KindNone, []string{"208.67.222.222", "208.67.220.220"}, "https://doh.opendns.com/dns-query"},
	{"dnssb", "DNS.SB", KindNone, []string{"185.222.222.222", "45.11.45.11"}, "https://doh.dns.sb/dns-query"},
	{"controld", "Control D", KindNone, []string{"76.76.2.0", "76.76.10.0"}, "https://freedns.controld.com/p0"},
	{"adguard-open", "AdGuard unfiltered", KindNone, []string{"94.140.14.140", "94.140.14.141"}, "https://unfiltered.adguard-dns.com/dns-query"},
	{"dns4eu-open", "DNS4EU unfiltered", KindNone, []string{"86.54.11.100", "86.54.11.200"}, "https://unfiltered.joindns4.eu/dns-query"},

	{"quad9", "Quad9", KindSecurity, []string{"9.9.9.9", "149.112.112.112"}, "https://dns.quad9.net/dns-query"},
	{"cloudflare-security", "Cloudflare Security", KindSecurity, []string{"1.1.1.2", "1.0.0.2"}, "https://security.cloudflare-dns.com/dns-query"},
	{"cleanbrowsing-security", "CleanBrowsing Security", KindSecurity, []string{"185.228.168.9", "185.228.169.9"}, "https://doh.cleanbrowsing.org/doh/security-filter/"},
	{"controld-security", "Control D Security", KindSecurity, []string{"76.76.2.1"}, "https://freedns.controld.com/p1"},
	{"dns4eu", "DNS4EU Protective", KindSecurity, []string{"86.54.11.1", "86.54.11.201"}, "https://protective.joindns4.eu/dns-query"},

	{"adguard", "AdGuard", KindAds, []string{"94.140.14.14", "94.140.15.15"}, "https://dns.adguard-dns.com/dns-query"},
	{"controld-ads", "Control D no ads", KindAds, []string{"76.76.2.2"}, "https://freedns.controld.com/p2"},
	{"dns4eu-ads", "DNS4EU no ads", KindAds, []string{"86.54.11.13", "86.54.11.213"}, "https://noads.joindns4.eu/dns-query"},

	{"cloudflare-family", "Cloudflare Family", KindFamily, []string{"1.1.1.3", "1.0.0.3"}, "https://family.cloudflare-dns.com/dns-query"},
	{"adguard-family", "AdGuard Family", KindFamily, []string{"94.140.14.15", "94.140.15.16"}, "https://family.adguard-dns.com/dns-query"},
	{"opendns-family", "OpenDNS FamilyShield", KindFamily, []string{"208.67.222.123", "208.67.220.123"}, "https://doh.familyshield.opendns.com/dns-query"},
	{"cleanbrowsing-family", "CleanBrowsing Family", KindFamily, []string{"185.228.168.168", "185.228.169.168"}, "https://doh.cleanbrowsing.org/doh/family-filter/"},
	{"dns4eu-family", "DNS4EU Family", KindFamily, []string{"86.54.11.12", "86.54.11.212"}, "https://child.joindns4.eu/dns-query"},
}

// Choice is the DNS of one server. An empty Main leaves everything to the server's own DNS, as before.
type Choice struct {
	// Main and Backup are ids of the catalog, or an address of the admin's own: an IP, IP:port or https:// URL.
	Main   string `json:"main" example:"cloudflare"`
	Backup string `json:"backup" example:"google"`
	// Doh asks the resolvers of the catalog over HTTPS; an address of the admin's own is asked as it is typed.
	Doh bool `json:"doh" example:"true"`
	// Answer makes the server answer the plain DNS its users send to any resolver.
	Answer bool `json:"answer" example:"true"`
}

// Find returns the resolver a choice names.
func Find(ref string) (Provider, error) {
	for _, p := range Catalog {
		if p.Id == ref {
			return p, nil
		}
	}
	return own(ref)
}

func own(address string) (Provider, error) {
	bad := fmt.Errorf("%q is not a DNS address: use an IP, IP:port or https:// address", address)
	p := Provider{Id: address, Name: address, Kind: KindOwn, Plain: []string{}}
	if strings.HasPrefix(address, "https://") {
		u, err := url.Parse(address)
		if err != nil || u.Hostname() == "" || u.User != nil || strings.ContainsAny(address, " ,\"") {
			return Provider{}, bad
		}
		p.Doh = address
		return p, nil
	}
	if ip, err := netip.ParseAddr(address); err == nil && ip.Zone() == "" {
		p.Plain = []string{address}
		return p, nil
	}
	if a, err := netip.ParseAddrPort(address); err == nil && a.Port() > 0 && a.Addr().Zone() == "" {
		p.Plain = []string{address}
		return p, nil
	}
	return Provider{}, bad
}

// ErrWeakerBackup guards the filter: Xray asks the backup about every name the main one blocks.
var ErrWeakerBackup = errors.New("the backup DNS has to block the same things as the main one, or it opens what the main one blocks")

// Validate refuses a choice that cannot work or would let blocked names through.
func (c Choice) Validate() error {
	if c.Main == "" {
		if c.Backup != "" {
			return errors.New("choose a main DNS before a backup")
		}
		return nil
	}
	main, err := Find(c.Main)
	if err != nil {
		return err
	}
	if c.Backup == "" {
		return nil
	}
	backup, err := Find(c.Backup)
	if err != nil {
		return err
	}
	if c.Backup == c.Main {
		return errors.New("the backup DNS is the same as the main one")
	}
	if main.Kind != KindNone && main.Kind != KindOwn && backup.Kind != main.Kind {
		return ErrWeakerBackup
	}
	return nil
}

// overHTTPS tells which way a resolver is asked: an address of the admin's own has one way only.
func (p Provider) overHTTPS(doh bool) bool {
	return p.Doh != "" && (doh || len(p.Plain) == 0)
}

func hostPort(address string) string {
	if _, err := netip.ParseAddrPort(address); err == nil {
		return address
	}
	return net.JoinHostPort(address, strconv.Itoa(53))
}
