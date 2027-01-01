package forwarder

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/carrier"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/identity"
)

const (
	ctunnelKernel = "ctunnel-kernel.sh"
	ctunnelMTU    = 1280
	ctunnelPad    = 16
)

// C-Tunnel's methods run its unmodified release: ctunnel-engine carries the packets, over a TUN interface
// that ctunnel-kernel.sh makes and points the entry's ports at, or for the port methods by itself.
var ctunnelEngine = Engine{
	ID: model.TunnelEngineCTunnel, Label: "C-Tunnel gaming", Repo: "CIAUB/C-Tunnel", Pinned: "v2.2.0",
	Companions: []string{ctunnelKernel},
	Transports: []ForwardingTransport{
		{ID: "game-udp", Label: "Game UDP (lowest delay)", Reverse: true, Direct: true},
		{ID: "game-fec", Label: "Game FEC (rebuilds a lost packet)", Reverse: true, Direct: true},
		{ID: "game-dup", Label: "Game duplicate (sends small packets twice)", Reverse: true, Direct: true},
		{ID: "game-dtls", Label: "Game DTLS look-alike", Reverse: true, Direct: true},
		{ID: "game-kcp", Label: "Game KCP (ports only, no interface)", Reverse: true, Direct: true},
		{ID: "wg-stealth", Label: "WireGuard look-alike (encrypted UDP)", Reverse: true, Direct: true},
		{ID: "rudp-fec", Label: "Reliable UDP with FEC (for a lossy path)", Reverse: true, Direct: true},
		{ID: "faketcp", Label: "Fake TCP (UDP that looks like TCP)", Reverse: true, Direct: true},
		{ID: "icmp", Label: "ICMP (hidden in ping packets)", Reverse: true, Direct: true},
		{ID: "stealth-tcp", Label: "Stealth TCP (TLS 1.3 records)", Reverse: true, Direct: true},
		{ID: "stealth-ws", Label: "Stealth WebSocket", Reverse: true, Direct: true},
		{ID: "tcp", Label: "TCP (ports only, no interface)", Reverse: true, Direct: true},
		{ID: "tcpmux", Label: "TCP multiplexed (ports only)", Reverse: true, Direct: true},
		{ID: "pck", Label: "Raw packets (ports only, needs root)", Reverse: true, Direct: true},
		{ID: "ws", Label: "WebSocket (ports only)", Reverse: true, Direct: true},
		{ID: "wsmux", Label: "WebSocket multiplexed (ports only)", Reverse: true, Direct: true},
		{ID: "wss", Label: "WebSocket over TLS (ports only)", Reverse: true, Direct: true},
		{ID: "wssmux", Label: "WebSocket over TLS multiplexed (ports only)", Reverse: true, Direct: true},
		{ID: "quic-datagram", Label: "QUIC (TCP and UDP ports in one TLS 1.3 connection)", Reverse: true, Direct: true},
		{ID: "udp", Label: "UDP (ports only, no interface)", Reverse: true, Direct: true},
		{ID: "udpmux", Label: "UDP multiplexed (ports only)", Reverse: true, Direct: true},
	},
	Options: ctunnelOptions,
	Ext:     ".env",
	// The engine takes its TLS identity from the directory of the file it reads, so each tunnel has its own.
	Args: func(config string) []string {
		return []string{"-config", strings.TrimSuffix(config, ".env") + ctunnelEngineFile}
	},
	Render: renderCTunnel,
	Files:  ctunnelFiles,
	Relay:  ctunnelRelay,
	asset:  ctunnelAsset,
	Before: func(binary, name string) []string { return ctunnelHelper(binary, "up", name) },
	After:  func(binary, name string) []string { return ctunnelHelper(binary, "down", name) },
	// The helper reads <CT_DIR>/tunnels/<name>.env, which is the supervisor's own file.
	Env: func(dir string) []string {
		root := filepath.Dir(dir)
		return []string{"CT_DIR=" + root, "CT_TRAFFIC_DIR=" + filepath.Join(root, "ctunnel-traffic")}
	},
	Pins: map[string]string{
		"ctunnel-offline-amd64.zip": "532fadea8b6ff53a3d627bac886fd1ba82e358c0c5722f66aa2066bb3b8c7033",
		"ctunnel-offline-arm64.zip": "478d4ab638944a80291a2490b1baefc2b737ae680148761b2231e9e97f02c3fa",
		"ctunnel-offline-armv7.zip": "38d0aaeed01e1a37ec1a7813c51207c9199d3daa3cda440f636d6a2804604868",
	},
	Preflight: func(transport string, options map[string]any) error {
		return CTunnelProbe(ctunnelPortsOnly(transport, options))
	},
	Preinstalled: true,
}

// CTunnelProbe is replaced by tests; it asks this server whether it can run C-Tunnel.
var CTunnelProbe = func(portsOnly bool) error {
	have := func(name string) bool { _, err := exec.LookPath(name); return err == nil }
	_, tunErr := os.Stat("/dev/net/tun")
	return ctunnelPreflight(portsOnly, os.Geteuid(), have, tunErr == nil)
}

// ctunnelPorts are the methods that carry forwarded ports by themselves, with no interface or firewall rule.
var ctunnelPorts = []string{"tcp", "tcpmux", "pck", "ws", "wsmux", "wss", "wssmux", "quic-datagram", "udp", "udpmux", "game-kcp"}

const (
	ctunnelEngineFile   = ".d/engine.env"
	ctunnelIdentityFile = ".d/transport-identity.pem"
)

var (
	ctunnelWebSocket = []string{"ws", "wsmux", "wss", "wssmux"}
	ctunnelWSS       = []string{"wss", "wssmux"}
	// ctunnelStreams can wrap their connection in TLS 1.3 with a pinned key.
	ctunnelStreams = []string{"tcp", "tcpmux", "ws", "wsmux", "wss", "wssmux", "stealth-tcp", "stealth-ws"}
	// ctunnelEither can run with an interface or as port forwarding only.
	ctunnelEither     = []string{"stealth-tcp", "stealth-ws", "game-dtls", "game-udp", "game-fec", "game-dup", "wg-stealth", "rudp-fec"}
	ctunnelInterfaces = []string{
		"game-udp", "game-fec", "game-dup", "game-dtls", "wg-stealth", "rudp-fec", "faketcp", "icmp", "stealth-tcp", "stealth-ws",
	}
	onOff = []string{"off", "on"}
)

var ctunnelOptions = []ForwardingSetting{
	{
		Key: "dialerIp", Choices: []string{}, Kind: settingKindIP, Optional: true,
		Label:   "Public IPv4 address of the end that dials (the exit in a reverse tunnel, the entry in a direct one). Needed for a direct tunnel over UDP, ICMP, fake TCP or raw packets; leave it empty otherwise",
		LabelFa: "آدرس IPv4 عمومی سروری که وصل می\u200cشود (در تانل معکوس سرور خروجی، در مستقیم سرور ورودی). فقط برای تانل مستقیم روی UDP، ICMP، Fake TCP یا بستهٔ خام لازم است؛ در بقیه خالی بگذارید",
	},
	{
		Key: "profile", Choices: []string{"eco", "turbo", "hyper"}, Default: "eco",
		Label:   "Performance profile. turbo and hyper open more connections and bigger buffers, and use more CPU and memory",
		LabelFa: "پروفایل کارایی. turbo و hyper اتصال و بافر بیشتری باز می\u200cکنند و پردازنده و حافظهٔ بیشتری مصرف می\u200cکنند",
	},
	{
		Key: "encrypt", Choices: onOff, Default: "off", Methods: ctunnelStreams,
		Label:   "Encrypt the connection with TLS 1.3 and check the other server by its key. Turn it on when the path between the servers is watched",
		LabelFa: "رمزنگاری اتصال با TLS 1.3 و شناسایی سرور مقابل با کلید آن. وقتی مسیر بین دو سرور زیر نظر است روشنش کنید",
	},
	{
		Key: "encryptPadding", Choices: []string{"0", "32", "64", "128", "256"}, Default: "0", Methods: ctunnelStreams,
		Label:   "Up to this many random bytes in each encrypted record, which hides packet sizes. Needs encrypt",
		LabelFa: "تا این مقدار بایت تصادفی در هر رکورد رمزشده، تا اندازهٔ بسته\u200cها معلوم نباشد. به encrypt نیاز دارد",
	},
	{
		Key: "encryptJitter", Choices: []string{"0", "5", "10", "25"}, Default: "0", Methods: ctunnelStreams,
		Label:   "Up to this many milliseconds of random delay in the handshake. Needs encrypt",
		LabelFa: "تا این مقدار میلی\u200cثانیه تأخیر تصادفی در دست\u200cدهی. به encrypt نیاز دارد",
	},
	{
		Key: "edge", Choices: []string{}, Kind: settingKindText, Methods: ctunnelWSS,
		Label:   "CDN host, with an optional port, that the dialling end connects to in place of the server. Needs encrypt",
		LabelFa: "آدرس CDN (با پورت دلخواه) که سرور وصل\u200cشونده به\u200cجای سرور مقابل به آن وصل می\u200cشود. به encrypt نیاز دارد",
	},
	{
		Key: "sni", Choices: []string{}, Kind: settingKindText, Methods: ctunnelWebSocket,
		Label:   "Host name shown by the WebSocket methods; empty uses the entry's IP",
		LabelFa: "نام دامنه\u200cای که روش\u200cهای وب\u200cسوکت نشان می\u200cدهند؛ خالی یعنی IP سرور ورودی",
	},
	{
		Key: "quicCongestion", Choices: []string{"reno", "bbr"}, Default: "reno", Methods: []string{"quic-datagram"},
		Label:   "Congestion control. bbr keeps more speed on a long path that loses packets",
		LabelFa: "کنترل ازدحام. bbr روی مسیر طولانی و پر افت سرعت بیشتری نگه می\u200cدارد",
	},
	{
		Key: "quicObfuscate", Choices: onOff, Default: "off", Methods: []string{"quic-datagram"},
		Label:   "Change the QUIC wire settings so the connection is harder to recognise",
		LabelFa: "تغییر شکل بسته\u200cهای QUIC تا اتصال سخت\u200cتر شناخته شود",
	},
	{
		Key: "fec", Choices: []string{"fixed", "adaptive"}, Default: "fixed", Methods: []string{"game-fec", "rudp-fec", "quic-datagram"},
		Label:   "Error correction. adaptive sends fewer spare packets while the path is clean and more when it loses packets",
		LabelFa: "تصحیح خطا. adaptive وقتی مسیر سالم است بستهٔ یدکی کمتر و وقتی افت دارد بیشتر می\u200cفرستد",
	},
	{
		Key: "handshake", Choices: onOff, Default: "off", Methods: []string{"faketcp"},
		Label:   "Open each fake connection with a real-looking TCP handshake, for a firewall that drops data without one",
		LabelFa: "شروع هر اتصال با دست\u200cدهی شبیه TCP واقعی، برای فایروالی که دادهٔ بدون دست\u200cدهی را دور می\u200cریزد",
	},
	{
		Key: "rstGuard", Choices: []string{"on", "off"}, Default: "on", Methods: []string{"faketcp"},
		Label:   "Stop this server's kernel from resetting the fake connection with a firewall rule",
		LabelFa: "جلوگیری از قطع اتصال ساختگی توسط هستهٔ سرور با یک قانون فایروال",
	},
	{
		Key: "interface", Choices: []string{"on", "off"}, Default: "on", Methods: ctunnelEither,
		Label:   "Make a network interface for the tunnel. off carries only the forwarded ports and works in a container without /dev/net/tun",
		LabelFa: "ساخت کارت شبکه برای تانل. off فقط پورت\u200cهای فوروارد را رد می\u200cکند و در کانتینر بدون /dev/net/tun هم کار می\u200cکند",
	},
	{
		Key: "realClientIp", Choices: onOff, Default: "off", Methods: ctunnelPorts,
		Label:   "Send each user's real address to the exit (PROXY protocol v2). The service behind every forwarded port must accept it",
		LabelFa: "فرستادن آدرس واقعی کاربر به خروجی (PROXY protocol v2). سرویس پشت همهٔ پورت\u200cهای فوروارد باید آن را بپذیرد",
	},
	{
		Key: "rate", Choices: []string{"0", "10", "20", "50", "100", "200", "500", "1000"}, Default: "0",
		Label:   "Speed limit of the tunnel in Mbit/s; 0 is no limit",
		LabelFa: "سقف سرعت تانل بر حسب مگابیت بر ثانیه؛ ۰ یعنی بدون سقف",
	},
	{
		Key: "mtu", Choices: []string{"1200", "1280", "1320", "1360", "1400", "1420", "1440"}, Default: "1280", Methods: ctunnelInterfaces,
		Label:   "Tunnel MTU for the interface methods. A higher one carries a little more per packet; lower it if big transfers stall",
		LabelFa: "MTU تانل برای روش\u200cهای کارت شبکه\u200cدار. عدد بزرگ\u200cتر در هر بسته کمی بیشتر جا می\u200cدهد؛ اگر انتقال\u200cهای بزرگ گیر می\u200cکنند کمش کنید",
	},
}

func ctunnelPreflight(portsOnly bool, euid int, have func(string) bool, hasTun bool) error {
	if euid != 0 {
		return errors.New("C-Tunnel binds ports, makes interfaces and sets firewall rules, so the panel must run as root")
	}
	if !have("bash") {
		return errors.New("C-Tunnel needs bash on this server")
	}
	if portsOnly {
		return nil
	}
	for _, tool := range []string{"ip", "iptables"} {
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
	return Asset{
		Name: "ctunnel-offline-" + cpu + ".zip", Member: "ctunnel-engine-linux-" + cpu,
		Extras: map[string]string{ctunnelKernel: ctunnelKernel},
	}, nil
}

var (
	ctunnelNameRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,9}$`)
	ctunnelSecretRe = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// ctunnelOption reads a setting, or fallback when it is empty or not one of the transport's.
func ctunnelOption(transport string, options map[string]any, key, fallback string) string {
	v, _ := options[key].(string)
	applies := slices.ContainsFunc(ctunnelOptions, func(o ForwardingSetting) bool { return o.Key == key && o.appliesTo(transport) })
	if v == "" || !applies {
		return fallback
	}
	return v
}

// ctunnelPortsOnly says whether a tunnel runs without an interface, by its method or by choice.
func ctunnelPortsOnly(transport string, options map[string]any) bool {
	return slices.Contains(ctunnelPorts, transport) || ctunnelOption(transport, options, "interface", "on") == "off"
}

// ctunnelRelay: with an interface the entry reaches the exit's relay at the exit's tunnel address, which needs no
// open port on the entry; the port methods forward it like any other port.
func ctunnelRelay(t model.ServerTunnel) (dial, door string) {
	port := strconv.Itoa(t.RelayPort)
	if ctunnelPortsOnly(t.Transport, t.Options) {
		return "127.0.0.1:" + port, ""
	}
	_, exit, err := carrier.Inner(t.Port)
	if err != nil {
		return "127.0.0.1:" + port, ""
	}
	return exit + ":" + port, exit + ":" + port
}

// SendsRealClientIP says whether every forwarded connection of t, the relay's included, starts with a PROXY header.
func SendsRealClientIP(t model.ServerTunnel) bool {
	return t.Engine == model.TunnelEngineCTunnel && ctunnelOption(t.Transport, t.Options, "realClientIp", "off") == "on"
}

func ctunnelIdentity(secret string) (pemText, pin string, err error) {
	cert, key, err := identity.Certificate(secret, "localhost")
	if err != nil {
		return "", "", err
	}
	block, _ := pem.Decode([]byte(cert))
	parsed, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(parsed.RawSubjectPublicKeyInfo)
	return cert + key, hex.EncodeToString(sum[:]), nil
}

func ctunnelEncrypted(p Plan) bool {
	return p.Transport == "quic-datagram" || ctunnelOption(p.Transport, p.Options, "encrypt", "off") == "on"
}

// ctunnelFiles are the engine's copy of the settings and, on the listening end of an encrypted tunnel, its key.
func ctunnelFiles(p Plan) (map[string]string, error) {
	text, err := renderCTunnel(p)
	if err != nil {
		return nil, err
	}
	files := map[string]string{ctunnelEngineFile: text}
	if ctunnelEncrypted(p) && p.Listens {
		if files[ctunnelIdentityFile], _, err = ctunnelIdentity(p.Secret); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// ctunnelName fits a tunnel's file name into the 15 characters the kernel gives an interface, "ct-" included.
func ctunnelName(file string) string {
	if ctunnelNameRe.MatchString(file) {
		return file
	}
	sum := sha256.Sum256([]byte(file))
	return "x" + hex.EncodeToString(sum[:])[:9]
}

func renderCTunnel(p Plan) (string, error) {
	if !ctunnelSecretRe.MatchString(p.Secret) {
		return "", errors.New("the C-Tunnel secret must be 64 hex digits")
	}
	option := func(key, fallback string) string { return ctunnelOption(p.Transport, p.Options, key, fallback) }
	portsOnly := ctunnelPortsOnly(p.Transport, p.Options)
	reverse := p.Listens == p.Entry
	stream := strings.HasPrefix(p.Transport, "stealth-")
	dialer := option("dialerIp", "")
	switch {
	case dialer != "":
		if _, err := parseIPv4(dialer); err != nil {
			return "", fmt.Errorf("the dialerIp setting: %w", err)
		}
	case p.Transport == "pck" || (!reverse && !portsOnly && !stream):
		// Only a listener that keeps no connection state has to know its peer beforehand.
		return "", errors.New("set the public IP address of the end that dials the tunnel")
	default:
		dialer = "0.0.0.0"
	}
	if _, err := parseIPv4(p.Host); err != nil {
		return "", fmt.Errorf("the tunnel address: %w", err)
	}
	forwards, err := ctunnelForwards(p, portsOnly)
	if err != nil {
		return "", err
	}
	entry, exit, err := carrier.Inner(p.Port)
	if err != nil {
		return "", err
	}
	port, mtu, pad := strconv.Itoa(p.Port), option("mtu", strconv.Itoa(ctunnelMTU)), strconv.Itoa(ctunnelPad)
	switch {
	case p.Transport == "icmp":
		port = "0"
	case portsOnly:
		mtu, pad = "0", "0"
	}
	env := [][2]string{
		{"NAME", ctunnelName(p.Name)},
		{"DEV", "ct-" + ctunnelName(p.Name)},
		{"KIND", p.Transport},
		{"PORT", port},
		{"MTU", mtu},
		{"SECRET", p.Secret},
		{"LANES", "1"},
		{"RATE_MBIT", option("rate", "0")},
		{"PADDING", pad},
		{"PROFILE", option("profile", "eco")},
	}
	local, remote := dialer, p.Host
	if p.Listens {
		local, remote = p.Host, dialer
	}
	direction := "0"
	if reverse {
		direction = "1"
	}
	role, tunLocal, tunRemote := "kharej", exit, entry
	if p.Entry {
		role, tunLocal, tunRemote = "iran", entry, exit
	}
	env = append(env, [2]string{"ROLE", role}, [2]string{"LOCAL_IP", local}, [2]string{"REMOTE_IP", remote},
		[2]string{"TUN_LOCAL4", tunLocal}, [2]string{"TUN_REMOTE4", tunRemote}, [2]string{"REVERSE", direction})
	if slices.Contains(ctunnelPorts, p.Transport) && !reverse {
		env = append(env, [2]string{"DIRECT_L4", "1"})
	}
	extra, err := ctunnelExtras(p, option)
	if err != nil {
		return "", err
	}
	env = append(env, extra...)
	if p.Entry && len(forwards) > 0 {
		env = append(env, [2]string{"FORWARDS", strings.Join(forwards, " ")})
	}
	var b strings.Builder
	for _, kv := range env {
		fmt.Fprintf(&b, "%s=%q\n", kv[0], kv[1])
	}
	return b.String(), nil
}

// ctunnelExtras writes the settings that belong to some methods only.
func ctunnelExtras(p Plan, option func(key, fallback string) string) ([][2]string, error) {
	var env [][2]string
	put := func(key, value string) { env = append(env, [2]string{key, value}) }
	flag := func(key, name string) {
		if option(key, "off") == "on" {
			put(name, "1")
		}
	}
	portsOnly := ctunnelPortsOnly(p.Transport, p.Options)
	if portsOnly && !slices.Contains(ctunnelPorts, p.Transport) {
		put("NO_INTERFACE", "1")
	}
	for _, key := range []string{"sni", "edge"} {
		host, _, _ := strings.Cut(option(key, ""), ":")
		if option(key, "") != "" && (len(host) > 253 || !ctunnelHostRe.MatchString(host)) {
			return nil, fmt.Errorf("the %s setting %q is not a valid host name", key, option(key, ""))
		}
	}
	if sni := option("sni", ""); sni != "" {
		if strings.Contains(sni, ":") {
			return nil, fmt.Errorf("the sni setting %q is not a valid host name", sni)
		}
		put("SNI", sni)
	}
	flag("realClientIp", "SEND_REAL_CLIENT_IP")
	flag("handshake", "FAKETCP_HANDSHAKE")
	if option("rstGuard", "on") == "off" {
		put("FAKETCP_RST_GUARD", "0")
	}
	if fec := option("fec", "fixed"); fec != "fixed" {
		if portsOnly && p.Transport != "quic-datagram" {
			return nil, errors.New("adaptive error correction needs the tunnel's interface")
		}
		put("FEC_MODE", fec)
	}
	if p.Transport == "quic-datagram" {
		put("QUIC_CONGESTION", option("quicCongestion", "reno"))
		flag("quicObfuscate", "QUIC_OBFUSCATE")
	}
	if !ctunnelEncrypted(p) {
		for _, key := range []string{"encryptPadding", "encryptJitter", "edge"} {
			if v := option(key, ""); v != "" && v != "0" {
				return nil, fmt.Errorf("the %s setting needs encrypt", key)
			}
		}
		return env, nil
	}
	_, pin, err := ctunnelIdentity(p.Secret)
	if err != nil {
		return nil, err
	}
	put("STREAM_TLS", "1")
	put("STREAM_PIN", pin)
	if p.Transport != "quic-datagram" {
		put("STREAM_PADDING", option("encryptPadding", "0"))
		put("STREAM_JITTER_MS", option("encryptJitter", "0"))
	}
	if edge := option("edge", ""); edge != "" && !p.Listens {
		put("STREAM_EDGE", edge)
	}
	return env, nil
}

// ctunnelForwards turns the plan's forwards into C-Tunnel's listen=target port pairs: the entry opens each
// port on every address and the exit receives it on the same tunnel address.
// The relay is the one loopback forward: it goes along only where no interface reaches the exit.
func ctunnelForwards(p Plan, portsOnly bool) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, f := range p.Forwards {
		listenHost, listen := splitEndpoint(f.Listen)
		if p.RelayPort > 0 && f == RelayForward(p.RelayPort) {
			if portsOnly {
				seen[listen] = true
				out = append(out, listen+"="+listen)
			}
			continue
		}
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

var ctunnelHostRe = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)
