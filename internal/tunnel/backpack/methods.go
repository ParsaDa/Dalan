package backpack

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/identity"
)

const (
	methodVision = "vision"
	methodXHTTP  = "xhttp"
	methodNative = "native"

	carrierMasque = "masque"
	carrierAWG    = "awg"

	defaultCoverSite = "www.microsoft.com"
)

var (
	plainTransports = []string{"tcp", "tcpmux", "stealth", "ws", "wss", "wsmux", "wssmux", "kcp", "quic", "udp", "xdi", "pck"}
	// coverMethods are tcpmux with an encryption of the same name, which the engine offers as transports of their own.
	coverMethods = []string{"sudoku", "ledger", "tide", "chameleon"}
	// httpsMethods wrap the tcp engine in a helper process that BackPack installs and runs itself.
	httpsMethods = []string{methodVision, methodXHTTP, methodNative}

	streamTransports = []string{"tcp", "tcpmux", "ws", "wss", "wsmux", "wssmux"}
	// selfDialling methods open their own connections; behind a helper process those settings reach nothing.
	selfDialling  = slices.Concat(plainTransports, coverMethods)
	kcpTransports = []string{"kcp", "xdi", "pck"}
	// certified are the methods whose entry end presents a TLS certificate.
	certified = []string{"wss", "wssmux", methodXHTTP, methodNative, carrierMasque}
)

func isCover(transport string) bool { return slices.Contains(coverMethods, transport) }
func isHTTPS(transport string) bool { return slices.Contains(httpsMethods, transport) }

// EntryListens tells whether the entry end of a tunnel opens the port: it does in a reverse tunnel, and over
// MASQUE, whose certificate belongs to the entry server.
func EntryListens(t model.ServerTunnel) bool {
	return t.Mode != model.TunnelModeDirect || methodOf(t) == carrierMasque
}

// methodOf is the transport of a reverse tunnel and the carrier of a direct one.
func methodOf(t model.ServerTunnel) string {
	if t.Mode == model.TunnelModeDirect {
		carrier, _ := t.Options["carrier"].(string)
		return carrier
	}
	return t.Transport
}

func textOption(t model.ServerTunnel, key, fallback string) string {
	if v, _ := t.Options[key].(string); v != "" {
		return v
	}
	return fallback
}

func intOption(t model.ServerTunnel, key string) int {
	n, _ := wholeNumber(t.Options[key])
	return int(n)
}

// checkCombination refuses the pairs of settings the engine refuses at start, where the panel can still say why.
func checkCombination(t model.ServerTunnel) error {
	encryption := textOption(t, "encryption", "")
	if t.Mode != model.TunnelModeDirect {
		for _, name := range t.FallbackTransports {
			if !slices.Contains(plainTransports, name) {
				return fmt.Errorf("%s cannot be a fallback transport", name)
			}
		}
		if len(t.FallbackTransports) > 0 && (isHTTPS(t.Transport) || isCover(t.Transport)) {
			return fmt.Errorf("%s takes no fallback transports", t.Transport)
		}
	}
	switch {
	case isHTTPS(t.Transport):
		if t.AcceptUDP {
			return fmt.Errorf("%s carries TCP only; turn UDP forwarding off", t.Transport)
		}
	case encryption == "scrap" && t.Transport != "tcp" && t.Transport != "tcpmux":
		return errors.New("the scrap encryption works on tcp and tcpmux only")
	}
	if splash, _ := t.Options["splash"].(bool); splash && encryption == "" && slices.Contains([]string{"tcp", "tcpmux", "ws", "wsmux"}, t.Transport) {
		return errors.New("splash needs an encryption on this transport")
	}
	if intOption(t, "certificate") > 0 && t.Transport == methodXHTTP && net.ParseIP(textOption(t, "tls_name", t.Address)) != nil {
		return errors.New("write the certificate's domain in tls_name")
	}
	data, parity := intOption(t, "fec_data"), intOption(t, "fec_parity")
	if (data > 0) != (parity > 0) {
		return errors.New("fec_data and fec_parity are set together")
	}
	if data > 0 && parity >= data {
		return errors.New("fec_parity must be smaller than fec_data")
	}
	if auth, _ := t.Options["fec_auth"].(bool); auth && data == 0 {
		return errors.New("fec_auth needs fec_data and fec_parity")
	}
	return nil
}

// tlsName is what the certificate of the entry end is issued for.
func tlsName(t model.ServerTunnel) string {
	name := textOption(t, "tls_name", t.Address)
	if t.Transport == methodXHTTP && net.ParseIP(name) != nil {
		return "cdn.jsdelivr.net" // XHTTP needs a host name; the private certificate is made for it
	}
	return name
}

// publicTLS says whether the entry end presents a stored certificate, which the exit end checks against the
// system's authorities instead of the certificate both ends derive.
func publicTLS(t model.ServerTunnel) bool {
	public, _ := t.Options["tls_public"].(bool)
	return public || intOption(t, "certificate") > 0
}

// CertificateID is the stored certificate the entry end presents, or 0.
func CertificateID(t model.ServerTunnel) int { return intOption(t, "certificate") }

// StoredCertificate reads a certificate and key from the panel's certificate store; the service layer sets it.
var StoredCertificate = func(int) (certPEM, keyPEM string, err error) {
	return "", "", errors.New("this panel has no certificate store")
}

const (
	certSuffix = ".tls.pem"
	keySuffix  = ".tls.key"
	caSuffix   = ".ca.pem"
)

// Files are the TLS files one end of a tunnel reads, by the suffix they get after the tunnel's name.
func Files(t model.ServerTunnel) (map[string]string, error) {
	method := methodOf(t)
	if !slices.Contains(certified, method) {
		return nil, nil
	}
	entry := t.Role == model.TunnelRolePortal
	if id := intOption(t, "certificate"); id > 0 && entry {
		cert, key, err := StoredCertificate(id)
		if err != nil {
			return nil, fmt.Errorf("tunnel %q: %w", t.Name, err)
		}
		return map[string]string{certSuffix: cert, keySuffix: key}, nil
	}
	if publicTLS(t) || method == "wss" || method == "wssmux" {
		return nil, nil
	}
	cert, key, err := identity.Certificate(t.UUID, tlsName(t))
	if err != nil {
		return nil, err
	}
	if entry {
		return map[string]string{certSuffix: cert, keySuffix: key}, nil
	}
	return map[string]string{caSuffix: cert}, nil
}

type tomlTable struct{ b strings.Builder }

func (w *tomlTable) text(key, value string) {
	fmt.Fprintf(&w.b, "%s = %s\n", key, strconv.Quote(value))
}

func (w *tomlTable) section(name string) { fmt.Fprintf(&w.b, "\n[%s]\n", name) }

// renderHelper writes the table of the helper that carries a Vision, XHTTP or Native tunnel.
func renderHelper(t model.ServerTunnel, base, arch string) string {
	var w tomlTable
	entry := t.Role == model.TunnelRolePortal
	side, public := "client", net.JoinHostPort(t.Address, strconv.Itoa(t.Port))
	if entry {
		side, public = "server", net.JoinHostPort("0.0.0.0", strconv.Itoa(t.Port))
	}
	endpoint := func() {
		if entry {
			w.text("listen", public)
		} else {
			w.text("server", public)
		}
	}
	certificate := func() {
		if entry {
			w.text("certificate", base+certSuffix)
			w.text("key", base+keySuffix)
		} else if !publicTLS(t) {
			w.text("ca_file", base+caSuffix)
		}
	}
	if t.Transport == methodNative {
		w.section(side + ".naive")
		if name := tlsName(t); !entry && (publicTLS(t) || net.ParseIP(name) == nil) {
			// Native has no separate TLS name: the client verifies the host it dials.
			public = net.JoinHostPort(name, strconv.Itoa(t.Port))
		}
		w.text("binary", helperPath(HelperRoot, helperTool(t), arch))
		endpoint()
		w.text("username", "u"+derivedHex(t.UUID, "native-user", 6))
		w.text("password", derivedHex(t.UUID, "native-password", 20))
		certificate()
		if n := intOption(t, "connections"); n > 0 && !entry {
			fmt.Fprintf(&w.b, "connections = %d\n", n)
		}
		return w.b.String()
	}
	w.section(side + ".xray")
	w.text("binary", helperPath(HelperRoot, helperXray, arch))
	endpoint()
	w.text("mode", t.Transport)
	w.text("uuid", derivedUUID(t.UUID, "xray-user"))
	if t.Transport == methodXHTTP {
		w.text("server_name", tlsName(t))
		w.text("path", "/"+derivedHex(t.UUID, "xhttp-path", 12))
		certificate()
		return w.b.String()
	}
	cover := textOption(t, "cover_site", defaultCoverSite)
	key := derivedX25519(t.UUID, "vision-key")
	w.text("server_name", cover)
	w.text("short_id", derivedHex(t.UUID, "vision-short-id", 8))
	if entry {
		w.text("target", net.JoinHostPort(cover, "443"))
		w.text("private_key", rawURL(key.Bytes()))
	} else {
		w.text("public_key", rawURL(key.PublicKey().Bytes()))
	}
	return w.b.String()
}

// renderMasque writes the MASQUE keys of the [l3] table.
func renderMasque(t model.ServerTunnel, base string) string {
	var w tomlTable
	w.text("masque_target", loopback(HelperPort("", carrierMasque, t.UUID)))
	if t.Role == model.TunnelRolePortal {
		w.text("masque_cert", base+certSuffix)
		w.text("masque_key", base+keySuffix)
		return w.b.String()
	}
	w.text("masque_server_name", tlsName(t))
	if !publicTLS(t) {
		w.text("masque_ca", base+caSuffix)
	}
	return w.b.String()
}

func hostPrefix(addr string) string {
	host, _, _ := strings.Cut(addr, "/")
	if strings.Contains(host, ":") {
		return host + "/128"
	}
	return host + "/32"
}

// renderAWG writes the [awg] table: a tunnel of its own over AmneziaWG, whose keys both ends derive.
func renderAWG(t model.ServerTunnel, ports []string) (string, error) {
	var w tomlTable
	entry := t.Role == model.TunnelRolePortal
	mine, theirs := derivedX25519(t.UUID, "awg-entry"), derivedX25519(t.UUID, "awg-exit")
	if !entry {
		mine, theirs = theirs, mine
	}
	w.b.WriteString("[awg]\n")
	w.text("interface", DirectInterface(t))
	w.text("address", hostPrefix(textOption(t, "local_ip", "")))
	w.text("peer_address", hostPrefix(textOption(t, "peer_ip", "")))
	w.text("private_key", std64(mine.Bytes()))
	w.text("peer_public_key", std64(theirs.PublicKey().Bytes()))
	w.text("preshared_key", std64(derive(t.UUID, "awg-psk", 32)))
	if entry {
		if net.ParseIP(t.Address) == nil {
			return "", errors.New("AmneziaWG needs the exit server's IP address, not a host name")
		}
		w.text("endpoint", net.JoinHostPort(t.Address, strconv.Itoa(t.Port)))
		w.b.WriteString("listen_port = 0\nkeepalive = 20\n")
	} else {
		fmt.Fprintf(&w.b, "listen_port = %d\nkeepalive = 0\n", t.Port)
	}
	w.b.WriteString("mtu = 1280\n")
	if len(ports) > 0 {
		fmt.Fprintf(&w.b, "ports = %s\naccept_udp = %t\n", quoteList(ports), t.AcceptUDP)
	}
	for _, key := range []string{"max_connections", "bandwidth_mbps"} {
		if n := intOption(t, key); n > 0 && entry {
			fmt.Fprintf(&w.b, "%s = %d\n", key, n)
		}
	}
	w.section("awg.obfuscation")
	w.b.WriteString("junk_count = 4\njunk_min = 40\njunk_max = 120\ns1 = 16\ns2 = 16\ns3 = 16\ns4 = 16\ncontent_padding = 16\n")
	seed := derive(t.UUID, "awg-headers", 16)
	for i := range 4 {
		word := uint64(seed[i*4]) | uint64(seed[i*4+1])<<8 | uint64(seed[i*4+2])<<16 | uint64(seed[i*4+3])<<24
		low := word%0x10000000 + uint64(i+1)*0x20000000
		w.text("h"+strconv.Itoa(i+1), fmt.Sprintf("%d-%d", low, low+1023))
	}
	w.text("header_protection_key", std64(derive(t.UUID, "awg-header-key", 32)))
	return w.b.String(), nil
}

func fileBase(dir, name string) string {
	path, err := filepath.Abs(filepath.Join(dir, name))
	if err != nil {
		return filepath.Join(dir, name)
	}
	return path
}

// SharedOptions are the options the setup link carries: the entry's stored certificate stays here, and the exit
// end learns only that it is one to check against public authorities.
func SharedOptions(options map[string]any) map[string]any {
	if _, ok := options["certificate"]; !ok {
		return options
	}
	shared := make(map[string]any, len(options))
	for key, value := range options {
		if key != "certificate" {
			shared[key] = value
		}
	}
	shared["tls_public"] = true
	return shared
}
