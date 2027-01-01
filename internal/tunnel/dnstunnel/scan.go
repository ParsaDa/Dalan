package dnstunnel

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// MaxScan is how many addresses one scan takes, about half an hour of work.
const MaxScan = 100_000

// scanPace starts 50 resolvers a second; each gets a small question for every type of record.
var scanPace = 20 * time.Millisecond

const (
	scanRounds    = 4
	scanFinalists = 200
)

// ReadResolvers finds the addresses in a list of any form: lines, commas, CSV, JSON, networks such as 10.0.0.0/24.
func ReadResolvers(text string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	add := func(ap netip.AddrPort) error {
		ip := ap.Addr()
		if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || seen[ap.String()] {
			return nil
		}
		if len(out) == MaxScan {
			return fmt.Errorf("the list has more than %d addresses; split it into smaller files", MaxScan)
		}
		seen[ap.String()] = true
		out = append(out, ap.String())
		return nil
	}
	for line := range strings.Lines(text) {
		line, _, _ = strings.Cut(line, "#")
		for _, word := range strings.FieldsFunc(line, func(r rune) bool { return strings.ContainsRune(" \t\r\n,;|\"'{}()<>\ufeff", r) }) {
			word = strings.TrimPrefix(word, "udp://")
			if strings.Count(word, "[") != strings.Count(word, "]") {
				word = strings.Trim(word, "[]")
			}
			if network, err := netip.ParsePrefix(word); err == nil {
				network = network.Masked()
				for ip := network.Addr(); network.Contains(ip); ip = ip.Next() {
					if err := add(netip.AddrPortFrom(ip.Unmap(), 53)); err != nil {
						return nil, err
					}
				}
				continue
			}
			addr, err := CleanResolver(word)
			if err != nil {
				continue
			}
			if err := add(netip.MustParseAddrPort(addr)); err != nil {
				return nil, err
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no address of a resolver was found in the file")
	}
	return out, nil
}

// ScanProgress is how far a scan is: how many addresses were asked, and how many of them reached the exit.
type ScanProgress struct{ Done, Total, Found int }

// Scan asks every address for the exit of a tunnel, measures the ones that reach it more closely and gives the
// best of them, best first. Closing enough ends the search early and goes on with what it has found.
func Scan(ctx context.Context, addrs []string, secret, domain string, enough <-chan struct{}, report func(ScanProgress)) []DNSResolver {
	p := newPool(Config{Secret: secret, VayDomain: domain}, defaultTiming)
	var mu sync.Mutex
	progress := ScanProgress{Total: len(addrs)}
	note := func(change func(*ScanProgress)) {
		mu.Lock()
		defer mu.Unlock()
		change(&progress)
		report(progress)
	}
	search, stop := context.WithCancel(ctx)
	defer stop()
	go func() {
		select {
		case <-enough:
			stop()
		case <-search.Done():
		}
	}()
	note(func(*ScanProgress) {})
	var busy sync.WaitGroup
	for _, addr := range addrs {
		if search.Err() != nil {
			break
		}
		busy.Go(func() {
			record, delay := firstAnswer(search, addr, secret, domain)
			if record != "" {
				p.learn(resolver{addr: addr, record: record, delay: delay, size: smallAnswer, seen: time.Now()})
			}
			note(func(s *ScanProgress) {
				s.Done++
				if record != "" {
					s.Found++
				}
			})
		})
		wait(search, scanPace)
	}
	busy.Wait()

	found := p.list()
	found = found[:min(len(found), scanFinalists)]
	for range scanRounds {
		for _, r := range found {
			if ctx.Err() != nil {
				break
			}
			busy.Go(func() { p.measure(ctx, r.Addr) })
			wait(ctx, scanPace)
		}
		busy.Wait()
	}
	kept := map[string]bool{}
	for _, r := range found {
		kept[r.Addr] = true
	}
	return slices.DeleteFunc(p.list(), func(r DNSResolver) bool { return !kept[r.Addr] || r.State == StateResting })
}

// firstAnswer tries all types of record at once, since most addresses of a list never answer at all.
func firstAnswer(ctx context.Context, addr, secret, domain string) (record string, delay time.Duration) {
	delays := make([]time.Duration, len(recordTypes))
	var busy sync.WaitGroup
	for i, t := range recordTypes {
		busy.Go(func() {
			if d, err := ask(ctx, addr, secret, domain, t.id, smallAnswer); err == nil {
				delays[i] = max(d, 1)
			}
		})
	}
	busy.Wait()
	for i, d := range delays {
		if d > 0 {
			return recordTypes[i].name, d
		}
	}
	return "", 0
}

// list gives every resolver that has answered, best first.
func (p *pool) list() []DNSResolver {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.listLocked()
}

func (p *pool) listLocked() []DNSResolver {
	var out []DNSResolver
	for _, r := range p.byAddr {
		out = append(out, r.view())
	}
	order := []string{StateMain, StateWeak, StateResting}
	slices.SortFunc(out, func(a, b DNSResolver) int {
		return cmp.Or(
			cmp.Compare(slices.Index(order, a.State), slices.Index(order, b.State)),
			cmp.Compare(a.DelayMs, b.DelayMs), cmp.Compare(a.Addr, b.Addr),
		)
	})
	return out
}
