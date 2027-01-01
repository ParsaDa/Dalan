// Package backpack runs server tunnels on the BackPack engine: it writes the engine's
// configuration, supervises one process per tunnel and reads the status it reports.
package backpack

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Transports are the carriers of BackPack's reverse engine, as its configuration spells them.
var Transports = slices.Concat(plainTransports, coverMethods, httpsMethods)

// A forwarded port is written into a quoted TOML string, so it may hold nothing that could end one.
var forwardPortPattern = regexp.MustCompile(`^[0-9A-Za-z.:\[\]=|-]+$`)

func knownTransport(name string) bool {
	return slices.Contains(Transports, name)
}

func quoteList(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = strconv.Quote(item)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// RenderConfig writes the BackPack configuration file for one end of a tunnel; dir holds its TLS files.
func RenderConfig(t model.ServerTunnel, dir string) (string, error) {
	if err := checkCombination(t); err != nil {
		return "", fmt.Errorf("tunnel %q: %w", t.Name, err)
	}
	if t.Mode == model.TunnelModeDirect {
		return renderDirect(t, dir)
	}
	if !knownTransport(t.Transport) {
		return "", fmt.Errorf("tunnel %q: unknown BackPack transport %q", t.Name, t.Transport)
	}
	for _, fallback := range t.FallbackTransports {
		if !knownTransport(fallback) {
			return "", fmt.Errorf("tunnel %q: unknown BackPack transport %q in the fallback list", t.Name, fallback)
		}
	}

	var b strings.Builder
	var ports []string
	switch t.Role {
	case model.TunnelRolePortal:
		ports = append(ports, t.ForwardPorts...)
		for _, port := range ports {
			if !forwardPortPattern.MatchString(port) {
				return "", fmt.Errorf("tunnel %q: forwarded port %q is not valid", t.Name, port)
			}
		}
		if t.RelayPort > 0 {
			ports = append(ports, RelayForward(t.RelayPort))
		}
		if len(ports) == 0 {
			return "", fmt.Errorf("tunnel %q: an entry tunnel needs at least one forwarded port", t.Name)
		}
		bind := net.JoinHostPort("0.0.0.0", strconv.Itoa(t.Port))
		if port := HelperPort(t.Transport, "", t.UUID); port > 0 {
			bind = loopback(port)
		}
		fmt.Fprintf(&b, "[server]\nbind_addr = %s\n", strconv.Quote(bind))
	case model.TunnelRoleBridge:
		remote := net.JoinHostPort(t.Address, strconv.Itoa(t.Port))
		if port := HelperPort(t.Transport, "", t.UUID); port > 0 {
			remote = loopback(port)
		}
		fmt.Fprintf(&b, "[client]\nremote_addr = %s\n", strconv.Quote(remote))
	default:
		return "", fmt.Errorf("tunnel %q: unknown role %q", t.Name, t.Role)
	}
	transport := t.Transport
	switch {
	case isCover(transport):
		transport = "tcpmux"
	case isHTTPS(transport):
		transport = "tcp"
	}
	fmt.Fprintf(&b, "transport = %s\ntoken = %s\n", strconv.Quote(transport), strconv.Quote(t.UUID))
	if isCover(t.Transport) {
		fmt.Fprintf(&b, "encryption = %s\n", strconv.Quote(t.Transport))
	}
	if t.Role == model.TunnelRolePortal {
		fmt.Fprintf(&b, "ports = %s\n", quoteList(ports))
		if t.AcceptUDP {
			b.WriteString("accept_udp = true\n")
		}
	}
	if len(t.FallbackTransports) > 0 {
		fmt.Fprintf(&b, "fallback_transports = %s\n", quoteList(t.FallbackTransports))
	}
	if err := renderOptions(&b, modeReverse, t.Transport, t.Role, t.Options); err != nil {
		return "", fmt.Errorf("tunnel %q: %w", t.Name, err)
	}
	base := fileBase(dir, t.FileName())
	switch {
	case isHTTPS(t.Transport):
		b.WriteString(renderHelper(t, base, runtime.GOARCH))
	case t.Role == model.TunnelRolePortal && slices.Contains(certified, t.Transport) && intOption(t, "certificate") > 0:
		fmt.Fprintf(&b, "tls_cert = %s\ntls_key = %s\n", strconv.Quote(base+certSuffix), strconv.Quote(base+keySuffix))
	}
	return b.String(), nil
}

// renderDirect writes the layer-3 configuration: the entry end dials the exit end, which listens. MASQUE turns
// that around, because the certificate is the entry server's.
func renderDirect(t model.ServerTunnel, dir string) (string, error) {
	for _, key := range []string{"carrier", "local_ip", "peer_ip"} {
		if _, ok := t.Options[key]; !ok {
			return "", fmt.Errorf("tunnel %q: a direct tunnel needs %s", t.Name, key)
		}
	}
	if err := ValidateOptions(modeDirect, methodOf(t), t.Options); err != nil {
		return "", fmt.Errorf("tunnel %q: %w", t.Name, err)
	}
	var b strings.Builder
	var ports []string
	switch t.Role {
	case model.TunnelRolePortal:
		for _, port := range t.ForwardPorts {
			if !forwardPortPattern.MatchString(port) {
				return "", fmt.Errorf("tunnel %q: forwarded port %q is not valid", t.Name, port)
			}
		}
		ports = append(ports, t.ForwardPorts...)
		if t.RelayPort > 0 && methodOf(t) == "pck" {
			ports = append(ports, RelayForward(t.RelayPort))
		}
	case model.TunnelRoleBridge:
	default:
		return "", fmt.Errorf("tunnel %q: unknown role %q", t.Name, t.Role)
	}
	if methodOf(t) == carrierAWG {
		text, err := renderAWG(t, ports)
		if err != nil {
			return "", fmt.Errorf("tunnel %q: %w", t.Name, err)
		}
		return text, nil
	}
	mode, addr := "dial", net.JoinHostPort(t.Address, strconv.Itoa(t.Port))
	if (t.Role == model.TunnelRolePortal) == EntryListens(t) {
		mode, addr = "listen", net.JoinHostPort("0.0.0.0", strconv.Itoa(t.Port))
	}
	fmt.Fprintf(&b, "[l3]\nmode = %q\naddr = %s\n", mode, strconv.Quote(addr))
	fmt.Fprintf(&b, "token = %s\niface = %s\n", strconv.Quote(t.UUID), strconv.Quote(DirectInterface(t)))
	// The addresses and the carrier come first because the engine reads them before anything else.
	for _, key := range []string{"carrier", "local_ip", "peer_ip"} {
		o, _ := findOption(modeDirect, key)
		text, err := renderValue(o, t.Options[key])
		if err != nil {
			return "", fmt.Errorf("tunnel %q: option %q: %w", t.Name, key, err)
		}
		fmt.Fprintf(&b, "%s = %s\n", key, text)
	}
	if len(ports) > 0 {
		fmt.Fprintf(&b, "ports = %s\n", quoteList(ports))
		if t.AcceptUDP {
			b.WriteString("accept_udp = true\n")
		}
	}
	if err := renderOptions(&b, modeDirect, methodOf(t), t.Role, t.Options, "carrier", "local_ip", "peer_ip"); err != nil {
		return "", fmt.Errorf("tunnel %q: %w", t.Name, err)
	}
	if methodOf(t) == carrierMasque {
		b.WriteString(renderMasque(t, fileBase(dir, t.FileName())))
	}
	return b.String(), nil
}

// DirectInterface names the network interface of a direct tunnel; it is kept short because Linux allows 15 characters.
func DirectInterface(t model.ServerTunnel) string {
	if methodOf(t) == carrierAWG {
		return "bpawg" + strconv.Itoa(t.Id)
	}
	return "dl" + strconv.Itoa(t.Id)
}

// Snapshot is the part of the engine's periodic status file the panel shows.
type Snapshot struct {
	Connected bool   `json:"connected"`
	Peer      string `json:"peer"`
	BytesIn   uint64 `json:"bytesIn"`
	BytesOut  uint64 `json:"bytesOut"`
	Uptime    string `json:"uptime"`
}

func snapshotPath(dir, name string) string { return filepath.Join(dir, name+".metrics.json") }

// ReadSnapshot reads the status file the engine writes next to a tunnel's configuration every 30 seconds.
func ReadSnapshot(dir, name string) (Snapshot, error) {
	raw, err := os.ReadFile(snapshotPath(dir, name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Snapshot{}, fmt.Errorf("tunnel %q has not reported its status yet", name)
		}
		return Snapshot{}, err
	}
	var file struct {
		Connected *bool  `json:"connected"`
		Peer      string `json:"peer"`
		BytesIn   uint64 `json:"bytes_in"`
		BytesOut  uint64 `json:"bytes_out"`
		Uptime    string `json:"uptime"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return Snapshot{}, fmt.Errorf("tunnel %q: unreadable status file: %w", name, err)
	}
	snap := Snapshot{Peer: file.Peer, BytesIn: file.BytesIn, BytesOut: file.BytesOut, Uptime: file.Uptime}
	if file.Connected != nil {
		snap.Connected = *file.Connected
	} else {
		snap.Connected = file.Peer != ""
	}
	return snap, nil
}
