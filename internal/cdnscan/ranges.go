// Package cdnscan finds the servers of a CDN that still get through, out of the ranges the CDN publishes.
package cdnscan

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const (
	// wholeUpTo is how many addresses are all tested; of longer lists one of every block of 256 is.
	wholeUpTo = 4096
	// maxFirst bounds the first round of a scan, whatever ranges somebody types.
	maxFirst    = 20000
	maxList     = 1 << 20
	blockBits   = 24
	listTimeout = 8 * time.Second
)

// Provider is a CDN and where it publishes its ranges.
type Provider struct {
	ID, Name, List string
	builtIn        []string
}

// Providers are the CDNs that can be scanned. The ranges are those their lists held on 2027-01-02, for a server
// that cannot open the list.
var Providers = []Provider{
	{ID: "arvan", Name: "ArvanCloud", List: "https://www.arvancloud.ir/en/ips.txt", builtIn: []string{
		"185.143.232.0/22", "188.229.116.16/30", "94.101.182.0/27", "2.144.3.128/28", "37.32.16.0/27", "37.32.17.0/27",
		"37.32.18.0/27", "37.32.19.0/27", "185.215.232.0/22", "178.131.120.48/28", "94.101.183.0/28", "78.157.36.112/28",
		"95.38.61.80/28", "193.24.119.0/29",
	}},
	{ID: "cloudflare", Name: "Cloudflare", List: "https://www.cloudflare.com/ips-v4", builtIn: []string{
		"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22", "141.101.64.0/18", "108.162.192.0/18",
		"190.93.240.0/20", "188.114.96.0/20", "197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
		"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	}},
}

// ProviderByID finds a CDN by its id.
func ProviderByID(id string) (Provider, bool) {
	i := slices.IndexFunc(Providers, func(p Provider) bool { return p.ID == id })
	if i < 0 {
		return Provider{}, false
	}
	return Providers[i], true
}

// Ranges gives the ranges the CDN publishes now, or the built-in ones when its list cannot be read.
func (p Provider) Ranges(ctx context.Context) (ranges []netip.Prefix, fresh bool) {
	if ranges, err := p.fetch(ctx); err == nil {
		return ranges, true
	}
	ranges, _ = ParseRanges(p.builtIn)
	return ranges, false
}

func (p Provider) fetch(ctx context.Context) ([]netip.Prefix, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.List, http.NoBody)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New(res.Status)
	}
	var lines []string
	for s := bufio.NewScanner(io.LimitReader(res.Body, maxList)); s.Scan(); {
		lines = append(lines, s.Text())
	}
	return ParseRanges(lines)
}

// ParseRanges reads IPv4 ranges or single addresses, each once. Only addresses of the internet are taken.
func ParseRanges(lines []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		p, err := netip.ParsePrefix(line)
		if a, single := netip.ParseAddr(line); single == nil {
			p, err = netip.PrefixFrom(a, a.BitLen()), nil
		}
		if err != nil || !p.Addr().Is4() {
			return nil, fmt.Errorf("%q is not an IPv4 address or range such as 185.143.232.0/22", line)
		}
		if p = p.Masked(); p.Bits() < 8 || !isPublic(p.Addr()) || !isPublic(last(p)) {
			return nil, fmt.Errorf("%s is not a range of a CDN", line)
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int {
		if c := a.Addr().Compare(b.Addr()); c != 0 {
			return c
		}
		return a.Bits() - b.Bits()
	})
	var kept []netip.Prefix // sorted, a range inside another comes after it
	for _, p := range out {
		if len(kept) == 0 || !kept[len(kept)-1].Overlaps(p) {
			kept = append(kept, p)
		}
	}
	if len(kept) == 0 {
		return nil, errors.New("there is no range to scan")
	}
	return kept, nil
}

func isPublic(a netip.Addr) bool {
	return a.IsGlobalUnicast() && !a.IsPrivate() && !netip.MustParsePrefix("100.64.0.0/10").Contains(a) && a.As4()[0] != 0
}

func number(a netip.Addr) uint32 {
	b := a.As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func address(n uint32) netip.Addr {
	return netip.AddrFrom4([4]byte{byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})
}

func size(p netip.Prefix) int { return 1 << (32 - p.Bits()) }

func last(p netip.Prefix) netip.Addr { return address(number(p.Addr()) + uint32(size(p)-1)) }

// Count is how many addresses ranges hold.
func Count(ranges []netip.Prefix) (n int) {
	for _, p := range ranges {
		n += size(p)
	}
	return n
}

// blockOf is the block of 256 addresses an address belongs to, in which the servers of a CDN mostly stand together.
func blockOf(a netip.Addr) netip.Prefix { return netip.PrefixFrom(a, blockBits).Masked() }

// firstRound picks what a scan asks first, in no order a filter could follow. whole is true when that is everything.
func firstRound(ranges []netip.Prefix) (out []netip.Addr, whole bool) {
	whole = Count(ranges) <= wholeUpTo
	for _, p := range ranges {
		step := 1
		if !whole {
			step = 1 << (32 - blockBits)
		}
		for at := 0; at < size(p); at += step {
			out = append(out, address(number(p.Addr())+uint32(at+rand.IntN(min(step, size(p)-at)))))
		}
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out[:min(len(out), maxFirst)], whole
}

// Size is how many addresses the built-in ranges hold.
func (p Provider) Size() int {
	ranges, _ := ParseRanges(p.builtIn)
	return Count(ranges)
}
