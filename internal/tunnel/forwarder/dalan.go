package forwarder

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/identity"
)

const (
	dalanAuto  = "auto"
	dalanHTTPS = "https"
	dalanUDP   = "udp"
	dalanPing  = "ping"

	dalanOwnCert = ".own.crt"
	dalanOwnKey  = ".own.key"
	dalanStatus  = ".status"

	// The UDP ranges Dalan picks from end where Linux starts to hand out ports to outgoing connections.
	dalanUDPFirst  = 20480
	dalanUDPCount  = 1024
	dalanUDPRanges = 12
)

// The Dalan tunnel is the panel's own engine, run as `x-ui dalan <file>`: HTTPS first, then UDP over many
// ports, then ping, and users' connections live through a change of way.
var dalanEngine = Engine{
	ID: model.TunnelEngineDalan, Label: "Dalan Tunnel", Pinned: "built in", Self: true,
	Transports: []ForwardingTransport{
		{ID: dalanAuto, Label: "All ways (HTTPS, then UDP, then ping)", Reverse: true, Direct: true},
		{ID: dalanHTTPS, Label: "HTTPS only", Reverse: true, Direct: true},
		{ID: dalanUDP, Label: "UDP on rotating ports only", Reverse: true, Direct: true},
		{ID: dalanPing, Label: "Ping (ICMP) only", Reverse: true, Direct: true},
	},
	Options:   dalanOptions,
	Ext:       ".json",
	Args:      func(config string) []string { return []string{"dalan", config} },
	Render:    renderDalan,
	Files:     dalanFiles,
	Preflight: dalanPreflight,
	Together:  "_dalan",
	Join:      joinDalan,
}

var dalanOptions = []ForwardingSetting{
	{
		Key: "domain", Choices: []string{}, Kind: settingKindText, Optional: true, Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "Domain of the server that listens. Dalan takes its certificate from this panel, so the tunnel looks like an ordinary site; without one it makes a certificate of its own, which is easier to notice",
		LabelFa: "دامنهٔ سروری که گوش می\u200cدهد. دالان سرتیفیکیت آن را از همین پنل برمی\u200cدارد تا تانل شبیه یک سایت معمولی باشد؛ اگر نباشد خودش یکی می\u200cسازد که راحت\u200cتر شناخته می\u200cشود",
	},
	{
		Key: "backupPort", Choices: []string{}, Kind: settingKindText, Optional: true, Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "Backup HTTPS port, used by itself while the first port is blocked. Leave it empty for none. Both servers need Dalan 0.8.3",
		LabelFa: "پورت پشتیبان HTTPS که وقتی پورت اول بسته شود خودش وارد کار می\u200cشود. خالی یعنی ندارد. هر دو سرور دالان 0.8.3 لازم دارند",
	},
	{
		Key: "smart", Choices: []string{"off", "on"}, Default: "off", Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "Smart: learn after how much data the filter cuts or slows a connection, and change each connection before that. Turn it on at both ends",
		LabelFa: "اسمارت: یاد می\u200cگیرد فیلترینگ بعد از چه حجمی اتصال را قطع یا کند می\u200cکند و هر اتصال را قبل از آن عوض می\u200cکند. روی هر دو سرور روشنش کنید",
	},
	{
		Key: "connections", Choices: []string{"4", "8", "16", "32"}, Default: "8", Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "HTTPS connections kept open",
		LabelFa: "تعداد اتصال\u200cهای HTTPS که باز می\u200cمانند",
	},
	{
		Key: "rotateMB", Choices: []string{"0", "4", "16", "64", "256"}, Default: "0", Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "Change each HTTPS connection after this many MB; 0 is never. Try 4 when every connection starts fast and then slows down",
		LabelFa: "عوض کردن هر اتصال HTTPS بعد از این چند مگابایت؛ ۰ یعنی هیچ\u200cوقت. اگر هر اتصال اولش سریع است و بعد کند می\u200cشود ۴ را امتحان کنید",
	},
	{
		Key: "udp", Choices: []string{"on", "off"}, Default: "on", Methods: []string{dalanAuto},
		Label:   "Go on over UDP when HTTPS is blocked",
		LabelFa: "ادامه روی UDP وقتی HTTPS بسته می\u200cشود",
	},
	{
		Key: "ping", Choices: []string{"on", "off"}, Default: "on", Methods: []string{dalanAuto},
		Label:   "Go on over ping when HTTPS and UDP are both blocked",
		LabelFa: "ادامه روی پینگ وقتی HTTPS و UDP هر دو بسته می\u200cشوند",
	},
	{
		Key: "udpPorts", Choices: []string{}, Kind: settingKindText, Optional: true, Methods: []string{dalanAuto, dalanUDP},
		Label:   "UDP ports that the listening server opens, such as 20480-21503 (1024 at most). Empty lets Dalan pick a free range. A firewall on that server has to let them in",
		LabelFa: "پورت\u200cهای UDP که سرور گوش\u200cدهنده باز می\u200cکند، مثل 20480-21503 (حداکثر ۱۰۲۴ تا). خالی یعنی دالان یک بازهٔ آزاد انتخاب کند. فایروال آن سرور باید این پورت\u200cها را باز بگذارد",
	},
	{
		Key: "pingMbit", Choices: []string{"20", "50", "100", "200", "500"}, Default: "100", Methods: []string{dalanAuto, dalanPing},
		Label:   "Speed limit of the ping way in Mbit/s, since a flood of pings draws attention",
		LabelFa: "سقف سرعت راه پینگ بر حسب مگابیت بر ثانیه، چون پینگ خیلی زیاد جلب توجه می\u200cکند",
	},
}

// DalanCertificate finds a certificate of this server for a name; the panel sets it.
var DalanCertificate = func(string) (certFile, keyFile string, ok bool) { return "", "", false }

// DalanPingProbe is replaced by tests; it asks this server whether it may send pings of its own.
var DalanPingProbe = dalan.PingProbe

func dalanPreflight(transport string, _ map[string]any) error {
	if transport != dalanPing {
		return nil
	}
	if err := DalanPingProbe(); err != nil {
		return fmt.Errorf("the ping way needs the panel to run as root: %w", err)
	}
	return nil
}

func dalanOption(transport string, options map[string]any, key string) string {
	i := slices.IndexFunc(dalanOptions, func(o ForwardingSetting) bool { return o.Key == key })
	v, _ := options[key].(string)
	if v = strings.TrimSpace(v); v == "" || !dalanOptions[i].appliesTo(transport) {
		return dalanOptions[i].Default
	}
	return v
}

func dalanWays(transport string, options map[string]any) []string {
	if transport != dalanAuto {
		return []string{transport}
	}
	ways := []string{dalanHTTPS}
	for _, way := range []string{dalanUDP, dalanPing} {
		if dalanOption(transport, options, way) == "on" {
			ways = append(ways, way)
		}
	}
	return ways
}

// DalanUDPRanges are the ranges to pick from for a tunnel, the one both ends use without being told first.
func DalanUDPRanges(relayPort int) []string {
	out := make([]string, dalanUDPRanges)
	for i := range out {
		first := dalanUDPFirst + (relayPort+i)%dalanUDPRanges*dalanUDPCount
		out[i] = fmt.Sprintf("%d-%d", first, first+dalanUDPCount-1)
	}
	return out
}

// DalanUDPRange is the range of UDP ports that the listening end of a tunnel opens; ok is false when it opens none.
func DalanUDPRange(t model.ServerTunnel) (first, last int, ok bool) {
	if t.Engine != model.TunnelEngineDalan || !slices.Contains(dalanWays(t.Transport, t.Options), dalanUDP) {
		return 0, 0, false
	}
	n, err := fmt.Sscanf(dalanUDPPorts(t.Transport, t.Options, t.RelayPort), "%d-%d", &first, &last)
	return first, last, n == 2 && err == nil
}

func dalanUDPPorts(transport string, options map[string]any, relayPort int) string {
	if v := dalanOption(transport, options, "udpPorts"); v != "" {
		return v
	}
	return DalanUDPRanges(relayPort)[0]
}

// DalanBackupPort is the second HTTPS port of a tunnel, 0 when it has none.
func DalanBackupPort(t model.ServerTunnel) int {
	if t.Engine != model.TunnelEngineDalan {
		return 0
	}
	port, _ := dalanBackupPort(t.Transport, t.Options, t.Port)
	return port
}

func dalanBackupPort(transport string, options map[string]any, first int) (int, error) {
	v := dalanOption(transport, options, "backupPort")
	if v == "" {
		return 0, nil
	}
	port, err := strconv.Atoi(v)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("the backup port %q is not a port", v)
	}
	if port == first {
		return 0, errors.New("the backup port has to differ from the first port")
	}
	return port, nil
}

// joinDalan writes the file of the process that runs every Dalan tunnel of this server.
func joinDalan(tunnels []model.ServerTunnel, rendered map[string]string) (string, error) {
	files := map[int]string{}
	for _, t := range tunnels {
		files[t.Id] = t.FileName()
	}
	out := dalan.File{Tunnels: map[string]dalan.Config{}}
	for _, t := range tunnels {
		var c dalan.Config
		if err := json.Unmarshal([]byte(rendered[t.FileName()]), &c); err != nil {
			return "", err
		}
		for _, id := range t.Backups {
			if file := files[id]; file != "" && c.Entry {
				c.Backups = append(c.Backups, file)
			}
		}
		out.Tunnels[t.FileName()] = c
	}
	text, err := json.MarshalIndent(out, "", "  ")
	return string(text), err
}

// DalanStatusFile is where the process of a tunnel writes what it is doing.
func DalanStatusFile(dir, name string) string { return filepath.Join(dir, name+dalanStatus) }

var dalanDomainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9-]{2,63}$`)

// dalanDomain is the name the dialling end asks for; a server without a domain is asked for by its address.
func dalanDomain(p Plan) (string, error) {
	domain := strings.ToLower(dalanOption(p.Transport, p.Options, "domain"))
	if domain == "" {
		return p.Host, nil
	}
	if len(domain) > 253 || !dalanDomainRe.MatchString(domain) {
		return "", fmt.Errorf("%q is not a domain name such as example.com", domain)
	}
	return domain, nil
}

func renderDalan(p Plan) (string, error) {
	ways := dalanWays(p.Transport, p.Options)
	cfg := dalan.Config{Name: p.Title, Entry: p.Entry, Secret: p.Secret, Paths: ways, Status: DalanStatusFile(p.Dir, p.Name)}
	for _, f := range p.Forwards {
		if !p.Entry { // the entry keeps the target, which finds the same service behind a backup tunnel
			f.Listen = ""
		}
		cfg.Forwards = append(cfg.Forwards, dalan.Forward{Listen: f.Listen, Target: f.Target, UDP: f.UDP})
	}
	if slices.Contains(ways, dalanUDP) {
		cfg.UDPPorts = dalanUDPPorts(p.Transport, p.Options, p.RelayPort)
	}
	if slices.Contains(ways, dalanPing) {
		cfg.PingMbit, _ = strconv.Atoi(dalanOption(p.Transport, p.Options, "pingMbit"))
	}
	cfg.Smart = slices.Contains(ways, dalanHTTPS) && dalanOption(p.Transport, p.Options, "smart") == "on"
	domain, err := dalanDomain(p)
	if err != nil {
		return "", err
	}
	port := strconv.Itoa(p.Port)
	https := slices.Contains(ways, dalanHTTPS)
	backup, err := dalanBackupPort(p.Transport, p.Options, p.Port)
	if err != nil {
		return "", err
	}
	if p.Listens {
		cfg.Listen = ":" + port
		if backup > 0 {
			cfg.BackupListen = ":" + strconv.Itoa(backup)
		}
		if https {
			cfg.Domain = domain
			var ok bool
			if cfg.Cert, cfg.Key, ok = DalanCertificate(domain); !ok {
				base := filepath.Join(p.Dir, p.Name)
				cfg.Cert, cfg.Key, cfg.OwnCertificate = base+dalanOwnCert, base+dalanOwnKey, true
			}
		}
	} else {
		if p.Host == "" {
			return "", errors.New("the tunnel has no address to dial")
		}
		cfg.Dial = net.JoinHostPort(strings.Trim(p.Host, "[]"), port)
		if backup > 0 {
			cfg.BackupDial = net.JoinHostPort(strings.Trim(p.Host, "[]"), strconv.Itoa(backup))
		}
		if https {
			cfg.Domain = domain
			cfg.Connections, _ = strconv.Atoi(dalanOption(p.Transport, p.Options, "connections"))
			cfg.RotateMB, _ = strconv.Atoi(dalanOption(p.Transport, p.Options, "rotateMB"))
		}
	}
	if err := cfg.Validate(); err != nil {
		return "", err
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	return string(out), err
}

// dalanFiles makes a certificate for a listening end that has none for its name.
func dalanFiles(p Plan) (map[string]string, error) {
	if !p.Listens || !slices.Contains(dalanWays(p.Transport, p.Options), dalanHTTPS) {
		return nil, nil
	}
	domain, err := dalanDomain(p)
	if err != nil {
		return nil, err
	}
	if _, _, ok := DalanCertificate(domain); ok {
		return nil, nil
	}
	cert, key, err := identity.Certificate(p.Secret, domain)
	if err != nil {
		return nil, err
	}
	return map[string]string{dalanOwnCert: cert, dalanOwnKey: key}, nil
}
