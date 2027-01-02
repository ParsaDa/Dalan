package dalan

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
)

// edges are the servers of a CDN that its domain can be asked at. Some may not reach the server behind them, so
// each attempt takes the next one until one works.
type edges struct {
	mu   sync.Mutex
	good string
	turn int
}

// lookupEdges is replaced by tests.
var lookupEdges = func(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// pick gives the address for one attempt: the one that worked last, or the next of typed and the domain's own.
func (e *edges) pick(ctx context.Context, addr string, typed []string) string {
	e.mu.Lock()
	good := e.good
	e.mu.Unlock()
	if good != "" {
		return good
	}
	host, port, _ := net.SplitHostPort(addr)
	all := slices.Clone(typed)
	if _, err := netip.ParseAddr(host); err == nil {
		all = append(all, host)
	} else if found, err := lookupEdges(ctx, host); err == nil {
		v6 := slices.DeleteFunc(slices.Clone(found), func(a netip.Addr) bool { return a.Unmap().Is4() })
		if len(v6) < len(found) { // many servers have no IPv6, and then each such address costs an attempt
			found = slices.DeleteFunc(found, func(a netip.Addr) bool { return !a.Unmap().Is4() })
		}
		slices.SortFunc(found, netip.Addr.Compare) // the DNS mixes them anew for every question
		for _, a := range found {
			if !slices.Contains(all, a.Unmap().String()) {
				all = append(all, a.Unmap().String())
			}
		}
	}
	if len(all) == 0 {
		return addr // dialling it says what is wrong with the name
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.turn++
	return net.JoinHostPort(all[(e.turn-1)%len(all)], port)
}

func (e *edges) learn(edge string, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err == nil || errors.Is(err, errSessionGone) {
		e.good = edge
	} else if e.good == edge {
		e.good = ""
	}
}
