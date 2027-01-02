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
	"unicode"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/identity"
)

const (
	dalanAuto  = "auto"
	dalanHTTPS = "https"
	dalanUDP   = "udp"
	dalanPing  = "ping"
	dalanRaw   = "raw"

	dalanOwnCert = ".own.crt"
	dalanOwnKey  = ".own.key"
	dalanStatus  = ".status"

	// The UDP ranges Dalan picks from end where Linux starts to hand out ports to outgoing connections.
	dalanUDPFirst  = 20480
	dalanUDPCount  = 1024
	dalanUDPRanges = 12
	// Raw packets go to the first ports of the same numbers, over TCP.
	dalanRawCount = 16
)

// The Dalan tunnel is the panel's own engine, run as `x-ui dalan <file>`: HTTPS first, then UDP over many
// ports, raw TCP packets and ping, and users' connections live through a change of way.
var dalanEngine = Engine{
	ID: model.TunnelEngineDalan, Label: "Dalan Tunnel", Pinned: "built in", Self: true,
	Transports: []ForwardingTransport{
		{ID: dalanAuto, Label: "All ways (HTTPS, CDN, UDP, raw TCP, then ping)", Reverse: true, Direct: true},
		{ID: dalanHTTPS, Label: "HTTPS only", Reverse: true, Direct: true},
		{ID: dalanUDP, Label: "UDP on rotating ports only", Reverse: true, Direct: true},
		{ID: dalanPing, Label: "Ping (ICMP) only", Reverse: true, Direct: true},
		{ID: dalanRaw, Label: "Raw TCP packets only, like paqet", Reverse: true, Direct: true},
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
		Key: "bothWays", Choices: []string{"off", "on"}, Default: "off", Methods: []string{dalanAuto, dalanHTTPS, dalanPing},
		Label:   "Connect from both servers, so that the tunnel goes on when a filter stops one direction only. The other server opens a port as well. Both servers need Dalan 0.8.3",
		LabelFa: "وصل شدن از هر دو سرور تا اگر فیلترینگ فقط یک جهت را بست تانل ادامه پیدا کند. سرور دیگر هم یک پورت باز می\u200cکند. هر دو سرور دالان 0.8.3 لازم دارند",
	},
	{
		Key: "backPort", Choices: []string{}, Kind: settingKindText, Optional: true, Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "Port that the other server opens for this. Empty means the same number as the tunnel's own port",
		LabelFa: "پورتی که سرور دیگر برای این کار باز می\u200cکند. خالی یعنی همان شمارهٔ پورت خود تانل",
	},
	{
		Key: "backAddress", Choices: []string{}, Kind: settingKindText, Optional: true, Methods: []string{dalanAuto, dalanHTTPS, dalanPing},
		Label:   "Address or domain of the other server. Empty means the address it connects from, which is known once it connected",
		LabelFa: "آدرس یا دامنهٔ سرور دیگر. خالی یعنی همان آدرسی که از آن وصل می\u200cشود، که بعد از اولین اتصال معلوم می\u200cشود",
	},
	{
		Key: "cdn", Choices: []string{}, Kind: settingKindText, Optional: true, Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "Domain behind a CDN such as ArvanCloud, used while no direct HTTPS way works. The CDN has to pass it on to the tunnel's port over HTTPS, with WebSocket on. Its traffic is billed by the CDN. Both servers need Dalan 0.8.3",
		LabelFa: "دامنه\u200cای پشت یک CDN مثل آروان، برای وقتی که هیچ راه مستقیم HTTPS کار نمی\u200cکند. CDN باید آن را با HTTPS به پورت تانل برساند و وب\u200cسوکتش روشن باشد. ترافیک آن را CDN حساب می\u200cکند. هر دو سرور دالان 0.8.3 لازم دارند",
	},
	{
		Key: "cdnAddresses", Choices: []string{}, Kind: settingKindText, Optional: true, Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "IP addresses of the CDN to try first, with commas between them. Some servers of a CDN may not reach your server while the internet is cut, and another one may. Empty tries those the domain leads to, one after the other",
		LabelFa: "آی\u200cپی\u200cهایی از CDN که اول امتحان شوند، با ویرگول بینشان. وقتی اینترنت قطع است شاید بعضی سرورهای CDN به سرور شما نرسند و یکی دیگر برسد. خالی یعنی آن\u200cهایی که دامنه نشان می\u200cدهد یکی\u200cیکی امتحان شوند",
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
		Key: "raw", Choices: []string{"on", "off"}, Default: "on", Methods: []string{dalanAuto},
		Label:   "Go on over raw TCP packets, as paqet does, when HTTPS and UDP are blocked: they belong to no connection, so a filter that watches connections sees none. Both servers need Dalan 0.8.4 running as root",
		LabelFa: "ادامه با بسته\u200cهای خام TCP، مثل paqet، وقتی HTTPS و UDP بسته می\u200cشوند: این بسته\u200cها مال هیچ اتصالی نیستند، پس فیلتری که اتصال\u200cها را می\u200cپاید چیزی نمی\u200cبیند. هر دو سرور دالان 0.8.4 با دسترسی root لازم دارند",
	},
	{
		Key: "ping", Choices: []string{"on", "off"}, Default: "on", Methods: []string{dalanAuto},
		Label:   "Go on over ping when nothing else gets through",
		LabelFa: "ادامه روی پینگ وقتی هیچ راه دیگری رد نمی\u200cشود",
	},
	{
		Key: "https", Choices: []string{"on", "off"}, Default: "on", Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "Direct HTTPS from the server that dials to the one that listens. Off means that no such connection is made or let in; a CDN still reaches the port. Both servers need Dalan 0.8.4",
		LabelFa: "HTTPS مستقیم از سروری که وصل می\u200cشود به سروری که گوش می\u200cدهد. خاموش یعنی چنین اتصالی نه ساخته و نه پذیرفته می\u200cشود؛ CDN همچنان به پورت می\u200cرسد. هر دو سرور دالان 0.8.4 لازم دارند",
	},
	{
		Key: "httpsBack", Choices: []string{"on", "off"}, Default: "on", Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "HTTPS in the other direction, from the server that listens, while bothWays is on. Both servers need Dalan 0.8.4",
		LabelFa: "HTTPS در جهت دیگر، از سروری که گوش می\u200cدهد، وقتی bothWays روشن است. هر دو سرور دالان 0.8.4 لازم دارند",
	},
	{
		Key: "backupWay", Choices: []string{"on", "off"}, Default: "on", Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "HTTPS on the backup port, when there is one. Both servers need Dalan 0.8.4",
		LabelFa: "HTTPS روی پورت پشتیبان، اگر تنظیم شده باشد. هر دو سرور دالان 0.8.4 لازم دارند",
	},
	{
		Key: "cdnWay", Choices: []string{"on", "off"}, Default: "on", Methods: []string{dalanAuto, dalanHTTPS},
		Label:   "The way through the CDN, when a CDN domain is set. Both servers need Dalan 0.8.4",
		LabelFa: "راه CDN، اگر دامنهٔ CDN تنظیم شده باشد. هر دو سرور دالان 0.8.4 لازم دارند",
	},
	{
		Key: "pingBack", Choices: []string{"on", "off"}, Optional: true, Methods: []string{dalanAuto, dalanPing},
		Label:   "Ping in the other direction, from the server that listens, while bothWays is on. Empty follows the ping setting. Both servers need Dalan 0.8.4",
		LabelFa: "پینگ در جهت دیگر، از سروری که گوش می\u200cدهد، وقتی bothWays روشن است. خالی یعنی مثل تنظیم ping. هر دو سرور دالان 0.8.4 لازم دارند",
	},
	{
		Key: "udpPorts", Choices: []string{}, Kind: settingKindText, Optional: true, Methods: []string{dalanAuto, dalanUDP},
		Label:   "UDP ports that the listening server opens, such as 20480-21503 (1024 at most). Empty lets Dalan pick a free range. A firewall on that server has to let them in",
		LabelFa: "پورت\u200cهای UDP که سرور گوش\u200cدهنده باز می\u200cکند، مثل 20480-21503 (حداکثر ۱۰۲۴ تا). خالی یعنی دالان یک بازهٔ آزاد انتخاب کند. فایروال آن سرور باید این پورت\u200cها را باز بگذارد",
	},
	{
		Key: "rawPorts", Choices: []string{}, Kind: settingKindText, Optional: true, Methods: []string{dalanAuto, dalanRaw},
		Label:   "TCP ports for the raw packets, such as 20480-20495 (64 at most). Empty takes the first 16 numbers of the UDP ports",
		LabelFa: "پورت\u200cهای TCP برای بسته\u200cهای خام، مثل 20480-20495 (حداکثر ۶۴ تا). خالی یعنی ۱۶ شمارهٔ اول پورت\u200cهای UDP",
	},
	{
		Key: "rawFlags", Choices: []string{"PA", "A", "mixed"}, Default: "PA", Methods: []string{dalanAuto, dalanRaw},
		Label:   "TCP flags of the raw packets: PA looks like data, A like plain answers, mixed is half of each. Try another when one gets through badly",
		LabelFa: "پرچم\u200cهای TCP بسته\u200cهای خام: PA شبیه داده است، A شبیه تأیید ساده و mixed نصف\u200cنصف. اگر یکی بد رد شد دیگری را امتحان کنید",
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

// DalanRawProbe is replaced by tests; it asks this server whether it may send raw packets.
var DalanRawProbe = dalan.RawProbe

func dalanPreflight(transport string, _ map[string]any) error {
	switch transport {
	case dalanPing:
		if err := DalanPingProbe(); err != nil {
			return fmt.Errorf("the ping way needs the panel to run as root: %w", err)
		}
	case dalanRaw:
		if err := DalanRawProbe(); err != nil {
			return fmt.Errorf("raw TCP packets need the panel to run as root on Linux: %w", err)
		}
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
	pingBack := dalanOption(transport, options, "bothWays") == "on" && dalanOption(transport, options, "pingBack") == "on"
	for _, way := range []string{dalanUDP, dalanRaw, dalanPing} {
		if dalanOption(transport, options, way) == "on" || way == dalanPing && pingBack {
			ways = append(ways, way)
		}
	}
	return ways
}

// dalanOff names the single ways that are switched off, as the engine calls them.
func dalanOff(transport string, options map[string]any) (off []string) {
	for _, s := range []struct{ key, way string }{
		{"https", "https"}, {"httpsBack", "back"}, {"backupWay", "backup"}, {"cdnWay", "cdn"}, {"ping", "ping"}, {"pingBack", "pingBack"},
	} {
		if dalanOption(transport, options, s.key) == "off" {
			off = append(off, s.way)
		}
	}
	return off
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

// DalanRawRange is the range of TCP ports that the listening end of a tunnel keeps for raw packets.
func DalanRawRange(t model.ServerTunnel) (first, last int, ok bool) {
	if t.Engine != model.TunnelEngineDalan || !slices.Contains(dalanWays(t.Transport, t.Options), dalanRaw) {
		return 0, 0, false
	}
	first, last, err := dalan.ParsePorts(dalanRawPorts(t.Transport, t.Options, t.RelayPort))
	return first, last, err == nil
}

func dalanRawPorts(transport string, options map[string]any, relayPort int) string {
	if v := dalanOption(transport, options, "rawPorts"); v != "" {
		return v
	}
	first, last, err := dalan.ParsePorts(dalanUDPPorts(transport, options, relayPort))
	if err != nil { // the UDP ports are refused with a message of their own
		return ""
	}
	return fmt.Sprintf("%d-%d", first, min(last, first+dalanRawCount-1))
}

// DalanBackupPort is the second HTTPS port of a tunnel, 0 when it has none.
func DalanBackupPort(t model.ServerTunnel) int {
	if t.Engine != model.TunnelEngineDalan {
		return 0
	}
	if dalanOption(t.Transport, t.Options, "backupWay") == "off" {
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

// DalanBackPort is the port that the dialling end of a tunnel opens for the other one, 0 when it opens none.
func DalanBackPort(t model.ServerTunnel) int {
	if t.Engine != model.TunnelEngineDalan || t.Transport == dalanPing || dalanOption(t.Transport, t.Options, "bothWays") != "on" ||
		dalanOption(t.Transport, t.Options, "httpsBack") == "off" {
		return 0
	}
	port, _ := dalanBackPort(t.Transport, t.Options, t.Port)
	return port
}

func dalanBackPort(transport string, options map[string]any, own int) (int, error) {
	v := dalanOption(transport, options, "backPort")
	if v == "" {
		return own, nil
	}
	port, err := strconv.Atoi(v)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("the port of the other server %q is not a port", v)
	}
	return port, nil
}

// dalanHost checks a domain or an address, with a port when one is allowed.
func dalanHost(what, v string, withPort bool) (string, error) {
	v = strings.ToLower(v)
	host := v
	if h, port, err := net.SplitHostPort(v); err == nil && withPort {
		if n, err := strconv.Atoi(port); err == nil && n > 0 && n <= 65535 {
			host = h
		}
	}
	if v != "" && net.ParseIP(host) == nil && (len(host) > 253 || !dalanDomainRe.MatchString(host)) {
		return "", fmt.Errorf("%s %q is not a domain name such as example.com", what, v)
	}
	return v, nil
}

// dalanBothWays adds what the ends need to dial each other.
func dalanBothWays(cfg *dalan.Config, p Plan) error {
	if dalanOption(p.Transport, p.Options, "bothWays") != "on" {
		return nil
	}
	back, err := dalanBackPort(p.Transport, p.Options, p.Port)
	if err != nil {
		return err
	}
	host, err := dalanHost("the address of the other server", dalanOption(p.Transport, p.Options, "backAddress"), false)
	if err != nil {
		return err
	}
	cfg.BackDomain = host
	if p.Listens {
		cfg.BackDial = net.JoinHostPort(host, strconv.Itoa(back))
		cfg.Connections, _ = strconv.Atoi(dalanOption(p.Transport, p.Options, "connections"))
		return nil
	}
	cfg.BackListen = ":" + strconv.Itoa(back)
	if slices.Contains(cfg.Paths, dalanHTTPS) {
		cfg.Cert, cfg.Key, cfg.OwnCertificate = dalanCertificate(p, host)
	}
	return nil
}

// dalanCertificate gives the files of a certificate for a name, one that Dalan makes when the panel has none.
func dalanCertificate(p Plan, domain string) (cert, key string, own bool) {
	if cert, key, ok := DalanCertificate(domain); ok {
		return cert, key, false
	}
	base := filepath.Join(p.Dir, p.Name)
	return base + dalanOwnCert, base + dalanOwnKey, true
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
	cfg := dalan.Config{Name: p.Title, Entry: p.Entry, Secret: p.Secret, Paths: ways, Off: dalanOff(p.Transport, p.Options), Status: DalanStatusFile(p.Dir, p.Name)}
	for _, f := range p.Forwards {
		if !p.Entry { // the entry keeps the target, which finds the same service behind a backup tunnel
			f.Listen = ""
		}
		cfg.Forwards = append(cfg.Forwards, dalan.Forward{Listen: f.Listen, Target: f.Target, UDP: f.UDP})
	}
	if slices.Contains(ways, dalanUDP) {
		cfg.UDPPorts = dalanUDPPorts(p.Transport, p.Options, p.RelayPort)
	}
	if slices.Contains(ways, dalanRaw) {
		cfg.RawPorts = dalanRawPorts(p.Transport, p.Options, p.RelayPort)
		cfg.RawFlags = dalanOption(p.Transport, p.Options, "rawFlags")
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
			cfg.Cert, cfg.Key, cfg.OwnCertificate = dalanCertificate(p, domain)
			if slices.Contains(cfg.Off, "https") && (backup == 0 || slices.Contains(cfg.Off, "backup")) {
				cfg.OwnCertificate = false // only a CDN sees it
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
	if err := dalanBothWays(&cfg, p); err != nil {
		return "", err
	}
	if cfg.CDN, err = dalanHost("the CDN domain", dalanOption(p.Transport, p.Options, "cdn"), true); err != nil {
		return "", err
	}
	if cfg.CDN != "" {
		cfg.CDNAddresses = strings.FieldsFunc(dalanOption(p.Transport, p.Options, "cdnAddresses"), func(r rune) bool {
			return r == ',' || r == '،' || unicode.IsSpace(r)
		})
	}
	if err := cfg.Validate(); err != nil {
		return "", err
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	return string(out), err
}

// dalanFiles makes a certificate for a listening end that has none for its name.
func dalanFiles(p Plan) (map[string]string, error) {
	if !slices.Contains(dalanWays(p.Transport, p.Options), dalanHTTPS) {
		return nil, nil
	}
	domain, err := dalanDomain(p)
	if !p.Listens {
		if dalanOption(p.Transport, p.Options, "bothWays") != "on" {
			return nil, nil
		}
		domain, err = dalanHost("the address of the other server", dalanOption(p.Transport, p.Options, "backAddress"), false)
	}
	if err != nil {
		return nil, err
	}
	if domain == "" { // the end that dials here goes by an address nobody typed
		domain = "localhost"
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
