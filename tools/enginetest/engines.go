package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
)

const (
	noTunnel      = "no-tunnel"
	noTunnelBBR   = "no-tunnel-bbr"
	dalanFailover = "dalan-failover"
	dalanPrefix   = "dalan-"
)

// allEngines is also the order they are tested in.
var allEngines = []string{
	noTunnel, noTunnelBBR, "dalan-auto", "dalan-smart", "dalan-https", "dalan-udp", "dalan-ping", dalanFailover,
	"backpack-stealth", "backpack-wssmux", "rathole-tls", "backhaul-wssmux",
}

const (
	sideIran   = "iran"
	sideAbroad = "abroad"
)

// command writes the engine's configuration into work and returns how to start this side, nil for no-tunnel.
func (p Plan) command(engine, side, work string) ([]string, error) {
	iran := side == sideIran
	write := func(name, text string) (string, error) {
		file := filepath.Join(work, name)
		return file, os.WriteFile(file, []byte(text), 0o600)
	}
	listen, dial := fmt.Sprintf("0.0.0.0:%d", p.Port), fmt.Sprintf("%s:%d", p.Iran, p.Port)
	forward := fmt.Sprintf("127.0.0.1:%d=127.0.0.1:%d", entryPort, exitPort)
	cert, key := p.certificate()
	switch {
	case engine == noTunnel, engine == noTunnelBBR:
		return nil, nil
	case strings.HasPrefix(engine, dalanPrefix):
		if engine == dalanFailover {
			// The engine takes the address of its UDP and ping ways from here too, so this cannot be 127.0.0.1.
			listen = fmt.Sprintf("0.0.0.0:%d", backPort)
		}
		b, err := json.Marshal(p.dalan(engine, iran, listen, dial, filepath.Join(work, statusFile)))
		if err != nil {
			return nil, err
		}
		file, err := write("dalan.json", string(b))
		if err != nil {
			return nil, err
		}
		self, err := os.Executable()
		return []string{self, "dalan", file}, err
	case strings.HasPrefix(engine, "backpack-"):
		method := strings.TrimPrefix(engine, "backpack-")
		text := fmt.Sprintf("[client]\nremote_addr = %q\n", dial)
		if iran {
			text = fmt.Sprintf("[server]\nbind_addr = %q\nports = [%q]\n", listen, forward)
			if method == "wssmux" {
				text += fmt.Sprintf("tls_cert = %q\ntls_key = %q\n", cert, key)
			}
		}
		// skip_optz keeps the engine from changing the server's own network settings.
		transport := fmt.Sprintf("transport = %q\ntoken = %q\nskip_optz = true\n", method, p.Secret)
		if method == "stealth" {
			transport = fmt.Sprintf("transport = \"tcpmux\"\nencryption = %q\ntoken = %q\nskip_optz = true\n", method, p.Secret)
		}
		file, err := write("backpack.toml", text+transport)
		return []string{p.path("bin/backpack"), "-c", file}, err
	case engine == "backhaul-wssmux":
		text := fmt.Sprintf("[client]\nremote_addr = %q\nconnection_pool = 8\nretry_interval = 3\ndial_timeout = 10\ntls_verify = false\n", dial)
		if iran {
			text = fmt.Sprintf("[server]\nbind_addr = %q\nports = [%q]\ntls_cert = %q\ntls_key = %q\nmux_con = 8\n", listen, forward, cert, key)
		}
		text += fmt.Sprintf("transport = \"wssmux\"\ntoken = %q\nnodelay = true\nskip_optz = true\nlog_level = \"warn\"\n"+
			"mux_version = 2\nmux_framesize = 32768\nmux_recievebuffer = 4194304\nmux_streambuffer = 2097152\n", p.Secret)
		file, err := write("backhaul.toml", text)
		return []string{p.path("bin/backhaul"), "-c", file}, err
	case engine == "rathole-tls":
		// Rathole checks the certificate, so both ends use the kit's own even when the domain has one.
		text := fmt.Sprintf("[client]\nremote_addr = %q\ndefault_token = %q\n[client.transport]\ntype = \"tls\"\n[client.transport.tls]\n"+
			"trusted_root = %q\nhostname = %q\n[client.services.test]\nlocal_addr = \"127.0.0.1:%d\"\n",
			dial, p.Secret, p.path("cert.pem"), p.Domain, exitPort)
		if iran {
			text = fmt.Sprintf("[server]\nbind_addr = %q\ndefault_token = %q\n[server.transport]\ntype = \"tls\"\n[server.transport.tls]\n"+
				"pkcs12 = %q\npkcs12_password = %q\n[server.services.test]\nbind_addr = \"127.0.0.1:%d\"\n",
				listen, p.Secret, p.path("cert.pfx"), bundlePassword, entryPort)
		}
		file, err := write("rathole.toml", text)
		return []string{p.path("bin/rathole"), file}, err
	}
	return nil, fmt.Errorf("unknown engine %q", engine)
}

func (p Plan) dalan(engine string, iran bool, listen, dial, status string) dalan.Config {
	c := dalan.Config{
		Entry: iran, Secret: p.Secret, Domain: p.Domain, UDPPorts: p.UDPPorts, PingMbit: 100, Status: status,
		Forwards: []dalan.Forward{{Listen: fmt.Sprintf("127.0.0.1:%d", entryPort), Target: fmt.Sprintf("127.0.0.1:%d", exitPort)}},
	}
	if iran {
		c.Listen = listen
		c.Cert, c.Key = p.certificate()
	} else {
		c.Dial = dial
	}
	switch way := strings.TrimPrefix(engine, dalanPrefix); way {
	case "https", "udp", "ping":
		c.Paths = []string{way}
	case "smart":
		c.Smart = true
	}
	return c
}
