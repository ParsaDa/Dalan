package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
)

const (
	entryPort = 27551 // where the Iran end opens the tunnel, on 127.0.0.1
	exitPort  = 27552 // where the abroad end answers, on 127.0.0.1
	backPort  = 27553 // behind the door that the failover test closes

	planFile = "plan.json"
)

// Plan is the same file on both servers.
type Plan struct {
	Iran     string   `json:"iran"`
	Abroad   string   `json:"abroad"`
	Port     int      `json:"port"`
	UDPPorts string   `json:"udpPorts"`
	Domain   string   `json:"domain"`
	Secret   string   `json:"secret"`
	MaxMB    int      `json:"maxMB"`
	Engines  []string `json:"engines"`
	// Cert and Key are the domain's own files on the Iran server; empty means the test certificate of the kit.
	Cert string `json:"cert,omitempty"`
	Key  string `json:"key,omitempty"`

	dir string
}

func loadPlan(dir string) (Plan, error) {
	p := Plan{dir: dir}
	b, err := os.ReadFile(filepath.Join(dir, planFile))
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("%s: %w", planFile, err)
	}
	return p, p.validate()
}

func (p Plan) validate() error {
	for _, a := range []string{p.Iran, p.Abroad} {
		if ip, err := netip.ParseAddr(a); err != nil || !ip.Is4() {
			return fmt.Errorf("%q is not an IPv4 address", a)
		}
	}
	if p.Port < 1 || p.Port > 65535 {
		return errors.New("port must be 1 to 65535")
	}
	if len(p.Secret) < 16 {
		return errors.New("the secret is too short, make the plan again with init")
	}
	if p.Domain == "" || strings.ContainsAny(p.Domain, "\"\\\n ") {
		return errors.New("the domain is not valid")
	}
	if p.MaxMB < 1 {
		return errors.New("maxMB must be at least 1")
	}
	if (p.Cert == "") != (p.Key == "") {
		return errors.New("set both cert and key, or neither")
	}
	if len(p.Engines) == 0 {
		return errors.New("no engine is chosen")
	}
	for _, e := range p.Engines {
		if !slices.Contains(allEngines, e) {
			return fmt.Errorf("unknown engine %q, use %s", e, strings.Join(allEngines, ", "))
		}
	}
	return nil
}

// probePort is the one UDP port both servers use when the filter is probed.
func (p Plan) probePort() (int, error) {
	first, _, err := dalan.ParseUDPPorts(p.UDPPorts)
	return first, err
}

func (p Plan) path(name string) string { return filepath.Join(p.dir, name) }

// certificate returns the files the Iran end shows on the port.
func (p Plan) certificate() (cert, key string) {
	if p.Cert != "" {
		return p.Cert, p.Key
	}
	return p.path("cert.pem"), p.path("key.pem")
}
