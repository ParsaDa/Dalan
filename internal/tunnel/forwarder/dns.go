package forwarder

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dnstunnel"
)

// DNSPort is the only port at which resolvers ask.
const DNSPort = 53

const dnsBoth = "both"

// The options of a DNS tunnel that both ends share.
const (
	DNSMasterDomain = "masterDomain"
	DNSVayDomain    = "vayDomain"
)

// dnsEngine is Master DNS, run as `x-ui dnstunnel <file>`: the entry asks ordinary resolvers for names of a
// domain whose name server is the exit, so it needs no connection between the two servers at all.
var dnsEngine = Engine{
	ID: model.TunnelEngineDNS, Label: "Master DNS", Pinned: "built in", Self: true,
	Transports: []ForwardingTransport{
		{ID: dnsBoth, Label: "MasterDNS and VayDNS side by side", Direct: true},
		{ID: dnstunnel.EngineMaster, Label: "MasterDNS only", Direct: true},
		{ID: dnstunnel.EngineVay, Label: "VayDNS only", Direct: true},
	},
	Options: []ForwardingSetting{
		{
			Key: DNSMasterDomain, Choices: []string{}, Kind: settingKindText, Optional: true,
			Label:   "Domain for MasterDNS, whose name server is the server abroad",
			LabelFa: "دامنهٔ MasterDNS که نیم\u200cسرور آن سرور خارج است",
		},
		{
			Key: DNSVayDomain, Choices: []string{}, Kind: settingKindText, Optional: true,
			Label:   "Domain for VayDNS, whose name server is the server abroad",
			LabelFa: "دامنهٔ VayDNS که نیم\u200cسرور آن سرور خارج است",
		},
	},
	Ext:      ".json",
	Args:     func(config string) []string { return []string{"dnstunnel", config} },
	Render:   renderDNS,
	Together: "_dns",
	Join:     joinDNS,
}

func dnsKnownFile(dir, name string) string { return filepath.Join(dir, name+".resolvers") }

func renderDNS(p Plan) (string, error) {
	if p.Port != DNSPort {
		return "", fmt.Errorf("a DNS tunnel works on port %d only", DNSPort)
	}
	if len(p.Forwards) != 1 {
		return "", errors.New("a DNS tunnel carries inbounds and its SOCKS door, no forwarded ports")
	}
	cfg := dnstunnel.Config{
		Name: p.Title, Entry: p.Entry, Secret: p.Secret, Relay: p.Forwards[0].Listen, Status: DalanStatusFile(p.Dir, p.Name),
	}
	if p.Entry {
		cfg.Known = dnsKnownFile(p.Dir, p.Name)
	}
	domain := func(engine, key string) (string, error) {
		v, _ := p.Options[key].(string)
		if used := p.Transport == dnsBoth || p.Transport == engine; !used && (p.Entry || v == "") {
			return "", nil // the exit answers for every domain, so the entry can change its engine without it
		}
		return dnstunnel.CleanDomain(v)
	}
	var err error
	if cfg.MasterDomain, err = domain(dnstunnel.EngineMaster, DNSMasterDomain); err != nil {
		return "", err
	}
	if cfg.VayDomain, err = domain(dnstunnel.EngineVay, DNSVayDomain); err != nil {
		return "", err
	}
	if err := cfg.Validate(); err != nil {
		return "", err
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	return string(out), err
}

// joinDNS writes the file of the process that runs every DNS tunnel of this server, with the resolvers that the
// entry end keeps to itself.
func joinDNS(tunnels []model.ServerTunnel, rendered map[string]string) (string, error) {
	out := dnstunnel.File{Tunnels: map[string]dnstunnel.Config{}}
	for _, t := range tunnels {
		var c dnstunnel.Config
		if err := json.Unmarshal([]byte(rendered[t.FileName()]), &c); err != nil {
			return "", err
		}
		if c.Entry {
			own := t.DNSOrDefault()
			c.Resolvers, c.OnlyOwn = slices.Concat(own.Resolvers, own.Scanned), own.OnlyOwn
		}
		out.Tunnels[t.FileName()] = c
	}
	text, err := json.MarshalIndent(out, "", "  ")
	return string(text), err
}
