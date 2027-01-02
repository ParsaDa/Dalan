package service

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

const (
	cdnAddressesOption = "cdnAddresses"
	maxCDNAddresses    = 16
)

var errDialsElsewhere = errors.New("the other server connects this tunnel, so the CDN has to be scanned in the panel of that server")

// cdnDomain is the domain behind a CDN a Dalan tunnel can be reached at, "" when it uses none.
func cdnDomain(t model.ServerTunnel) string {
	domain, _ := t.Options["cdn"].(string)
	if way, _ := t.Options["cdnWay"].(string); t.Engine != model.TunnelEngineDalan || t.Transport == "ping" || way == "off" {
		return ""
	}
	return strings.TrimSpace(domain)
}

func cdnAddressesOf(t model.ServerTunnel) []string {
	text, _ := t.Options[cdnAddressesOption].(string)
	return slices.DeleteFunc(strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" ,،\n\t", r) }), func(a string) bool { return a == "" })
}

func withoutCDNAddresses(options map[string]any) map[string]any {
	out := maps.Clone(options)
	delete(out, cdnAddressesOption)
	return out
}

// keepFoundAddresses carries what a scan on this server found into the settings the other end sends anew.
func keepFoundAddresses(stored, fresh *model.ServerTunnel) {
	if sent, _ := fresh.Options[cdnAddressesOption].(string); stored.CDNFoundHere && sent == "" && cdnDomain(*stored) == cdnDomain(*fresh) {
		fresh.Options[cdnAddressesOption], fresh.CDNFoundHere = stored.Options[cdnAddressesOption], true
	}
}

// SetCDNAddresses has the end of a tunnel that connects try these servers of the CDN first; none clears them.
func (s *TunnelService) SetCDNAddresses(id int, addresses []string) error {
	directMu.Lock()
	defer directMu.Unlock()
	t, err := s.get(id)
	if err != nil {
		return err
	}
	if cdnDomain(*t) == "" {
		return fmt.Errorf("tunnel %q uses no CDN domain", t.Name)
	}
	here := forwarder.Dials(*t)
	if !here && t.NodeId == 0 {
		return errDialsElsewhere
	}
	if len(addresses) > maxCDNAddresses {
		return fmt.Errorf("at most %d addresses can be used", maxCDNAddresses)
	}
	for _, a := range addresses {
		if ip, err := netip.ParseAddr(a); err != nil || !speedtest.Pingable(ip) {
			return fmt.Errorf("%q is not a public IPv4 address", a)
		}
	}
	next := *t
	next.Options = withoutCDNAddresses(t.Options)
	next.CDNFoundHere = len(addresses) > 0 && t.Role == model.TunnelRoleBridge
	if len(addresses) > 0 {
		next.Options[cdnAddressesOption] = strings.Join(addresses, ", ")
	}
	if err := forwarder.Validate(next); err != nil {
		return err
	}
	return s.commitEdit(t, &next)
}
