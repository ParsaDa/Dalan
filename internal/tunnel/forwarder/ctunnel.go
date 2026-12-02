package forwarder

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/carrier"
)

const (
	ctunnelKernel = "ctunnel-kernel.sh"
	ctunnelMTU    = 1380
	ctunnelPad    = 16
)

// C-Tunnel's gaming methods run its unmodified release: ctunnel-engine carries the packets over a TUN
// interface that ctunnel-kernel.sh makes and, on the entry, points the forwarded ports at.
var ctunnelEngine = Engine{
	ID: model.TunnelEngineCTunnel, Label: "C-Tunnel gaming", Repo: "CIAUB/C-Tunnel", Pinned: "v2.1.1",
	Relayless: true, Companion: ctunnelKernel,
	Transports: []ForwardingTransport{
		{ID: "game-udp", Label: "Game UDP (lowest delay)", Reverse: true, Direct: true},
		{ID: "game-fec", Label: "Game FEC (rebuilds a lost packet)", Reverse: true, Direct: true},
		{ID: "game-dup", Label: "Game duplicate (sends small packets twice)", Reverse: true, Direct: true},
		{ID: "game-dtls", Label: "Game DTLS look-alike", Reverse: true, Direct: true},
	},
	Options: []ForwardingSetting{
		{Key: "dialerIp", Label: "Public IPv4 address of the end that dials (the exit in a reverse tunnel, the entry in a direct one)", Choices: []string{}, Kind: settingKindIP},
		{Key: "profile", Label: "Performance profile", Choices: []string{"eco", "turbo", "hyper"}, Default: "eco"},
	},
	Ext:    ".env",
	Args:   func(config string) []string { return []string{"-config", config} },
	Render: renderCTunnel,
	asset:  ctunnelAsset,
	Before: func(binary, name string) []string { return ctunnelHelper(binary, "up", name) },
	After:  func(binary, name string) []string { return ctunnelHelper(binary, "down", name) },
	// The helper reads <CT_DIR>/tunnels/<name>.env, which is the supervisor's own file.
	Env: func(dir string) []string {
		root := filepath.Dir(dir)
		return []string{"CT_DIR=" + root, "CT_TRAFFIC_DIR=" + filepath.Join(root, "ctunnel-traffic")}
	},
	Pins: map[string]string{
		"ctunnel-offline-amd64.zip": "b4f3f7ba2fd57c8357f76aa83641643db56da5a3bdc0608bfd58f3378dc08647",
		"ctunnel-offline-arm64.zip": "5d3a1643c599599cb7ed6c455a63c5b84a3972e0ae72fd0537d2e2043d00bd7e",
		"ctunnel-offline-armv7.zip": "fa191e8d79056416206f8efafa7cb5b7f65e0a253274fb848ccc8dab77669abe",
	},
	Preflight: func() error { return CTunnelProbe() },
}

// CTunnelProbe is replaced by tests; it asks this server whether it can run C-Tunnel.
var CTunnelProbe = func() error {
	have := func(name string) bool { _, err := exec.LookPath(name); return err == nil }
	_, tunErr := os.Stat("/dev/net/tun")
	return ctunnelPreflight(os.Geteuid(), have, tunErr == nil)
}

func ctunnelPreflight(euid int, have func(string) bool, hasTun bool) error {
	if euid != 0 {
		return errors.New("C-Tunnel makes network interfaces and firewall rules, so the panel must run as root")
	}
	for _, tool := range []string{"ip", "iptables", "bash"} {
		if !have(tool) {
			return fmt.Errorf("C-Tunnel needs %s on this server", tool)
		}
	}
	if !hasTun {
		return errors.New("C-Tunnel needs /dev/net/tun, which this server does not have (a container usually has none)")
	}
	return nil
}

func ctunnelHelper(binary, action, name string) []string {
	return []string{filepath.Join(filepath.Dir(binary), ctunnelKernel), action, name}
}

func ctunnelAsset(_, arch string) (Asset, error) {
	cpu := map[string]string{"amd64": "amd64", "arm64": "arm64", "arm": "armv7"}[arch]
	if cpu == "" {
		return Asset{}, fmt.Errorf("C-Tunnel publishes no build for this processor (%s)", arch)
	}
	return Asset{Name: "ctunnel-offline-" + cpu + ".zip", Member: "ctunnel-engine-linux-" + cpu}, nil
}

var (
	ctunnelNameRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,9}$`)
	ctunnelSecretRe = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func renderCTunnel(p Plan) (string, error) {
	if p.RelayPort != 0 {
		return "", errors.New("C-Tunnel carries no Xray relay; it carries the forwarded ports only")
	}
	if !ctunnelNameRe.MatchString(p.Name) {
		return "", errors.New("a C-Tunnel tunnel name is 1-10 characters of a-z, 0-9 and '-', starting with a letter or digit")
	}
	if !ctunnelSecretRe.MatchString(p.Secret) {
		return "", errors.New("the C-Tunnel secret must be 64 hex digits")
	}
	dialer, _ := p.Options["dialerIp"].(string)
	if dialer == "" {
		return "", errors.New("set the public IP address of the end that dials the tunnel")
	}
	if _, err := parseIPv4(dialer); err != nil {
		return "", fmt.Errorf("the dialerIp setting: %w", err)
	}
	if _, err := parseIPv4(p.Host); err != nil {
		return "", fmt.Errorf("the tunnel address: %w", err)
	}
	forwards, err := ctunnelForwards(p)
	if err != nil {
		return "", err
	}
	entry, exit, err := carrier.Inner(p.Port)
	if err != nil {
		return "", err
	}
	profile := "eco"
	if v, _ := p.Options["profile"].(string); v != "" {
		profile = v
	}
	env := [][2]string{
		{"NAME", p.Name}, {"DEV", "ct-" + p.Name}, {"KIND", p.Transport},
		{"PORT", strconv.Itoa(p.Port)}, {"MTU", strconv.Itoa(ctunnelMTU)}, {"SECRET", p.Secret},
		{"LANES", "1"}, {"RATE_MBIT", "0"}, {"PADDING", strconv.Itoa(ctunnelPad)}, {"PROFILE", profile},
	}
	local, remote := dialer, p.Host
	if p.Listens {
		local, remote = p.Host, dialer
	}
	reverse := "0"
	if p.Listens == p.Entry {
		reverse = "1"
	}
	role, tunLocal, tunRemote := "kharej", exit, entry
	if p.Entry {
		role, tunLocal, tunRemote = "iran", entry, exit
	}
	env = append(env, [2]string{"ROLE", role}, [2]string{"LOCAL_IP", local}, [2]string{"REMOTE_IP", remote},
		[2]string{"TUN_LOCAL4", tunLocal}, [2]string{"TUN_REMOTE4", tunRemote}, [2]string{"REVERSE", reverse})
	if p.Entry && len(forwards) > 0 {
		env = append(env, [2]string{"FORWARDS", strings.Join(forwards, " ")})
	}
	var b strings.Builder
	for _, kv := range env {
		fmt.Fprintf(&b, "%s=%q\n", kv[0], kv[1])
	}
	return b.String(), nil
}

// ctunnelForwards turns the plan's forwards into C-Tunnel's listen=target port pairs: the entry opens each
// port on every address and the exit receives it on the same tunnel address.
func ctunnelForwards(p Plan) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, f := range p.Forwards {
		listenHost, listen := splitEndpoint(f.Listen)
		targetHost, target := splitEndpoint(f.Target)
		switch {
		case listenHost != "0.0.0.0":
			return nil, fmt.Errorf("C-Tunnel opens a forwarded port on every address of the entry, not on %s", listenHost)
		case targetHost != "127.0.0.1" && targetHost != "0.0.0.0":
			return nil, fmt.Errorf("C-Tunnel delivers a forwarded port to the tunnel address of the exit, not to %s", targetHost)
		case listen == strconv.Itoa(p.Port):
			return nil, fmt.Errorf("port %s is the tunnel's own port; forward other ports", listen)
		case seen[listen]:
			return nil, fmt.Errorf("port %s is forwarded twice", listen)
		}
		seen[listen] = true
		out = append(out, listen+"="+target)
	}
	return out, nil
}

func splitEndpoint(s string) (host, port string) {
	i := strings.LastIndex(s, ":")
	return s[:i], s[i+1:]
}
