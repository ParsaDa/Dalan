package dalan

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
)

const (
	defaultConnections = 8
	maxConnections     = 64
	minSecret          = 16

	pathHTTPS   = "https"
	pathBackup  = "backup"
	pathUDP     = "udp"
	pathPing    = "ping"
	pathRaw     = "raw"
	maxPingMbit = 1000
	// Through a site that stands before the listening end, and two ways opened by the end that otherwise listens.
	pathCDN      = "cdn"
	pathBack     = "back"
	pathPingBack = "pingBack"
)

// Forward is a port the entry end opens and the address the exit end delivers it to.
type Forward struct {
	Listen string `json:"listen,omitempty"`
	Target string `json:"target,omitempty"`
	UDP    bool   `json:"udp,omitempty"`
}

// Config is one end of a tunnel. The end with Listen waits for the end with Dial; either may be the entry.
type Config struct {
	// Name is what the log calls the tunnel.
	Name   string `json:"name,omitempty"`
	Entry  bool   `json:"entry"`
	Secret string `json:"secret"`
	Listen string `json:"listen,omitempty"`
	Cert   string `json:"cert,omitempty"`
	Key    string `json:"key,omitempty"`
	Dial   string `json:"dial,omitempty"`
	Domain string `json:"domain,omitempty"`
	// BackupListen and BackupDial are a second HTTPS port, used while the first is blocked; empty means none.
	BackupListen string `json:"backupListen,omitempty"`
	BackupDial   string `json:"backupDial,omitempty"`
	// BackListen is where the dialling end waits for the other one to dial it in turn, and BackDial is that address
	// at the listening end; without a host it is wherever the other end came from. A filter may stop one direction only.
	BackListen string `json:"backListen,omitempty"`
	BackDial   string `json:"backDial,omitempty"`
	BackDomain string `json:"backDomain,omitempty"`
	// CDN is a domain, with a port or for 443, whose CDN passes visitors on to the HTTPS port of the listening end.
	CDN string `json:"cdn,omitempty"`
	// CDNAddresses are servers of the CDN to try before those the domain names, as IP addresses.
	CDNAddresses []string `json:"cdnAddresses,omitempty"`
	// Connections is how many HTTPS connections the dialling end keeps; RotateMB replaces each after so much data.
	Connections int `json:"connections,omitempty"`
	RotateMB    int `json:"rotateMB,omitempty"`
	// Smart learns after how much data the line cuts or slows a connection, and replaces each before that.
	Smart    bool      `json:"smart,omitempty"`
	Forwards []Forward `json:"forwards"`
	// Paths are the ways through, best first; empty means every one that is set up.
	Paths []string `json:"paths,omitempty"`
	// Off are single ways that this end neither opens nor answers, by the names the status gives them.
	Off []string `json:"off,omitempty"`
	// UDPPorts is the range the listening end opens, "20000-21023"; UDPHop is how many packets one pair carries.
	UDPPorts string `json:"udpPorts,omitempty"`
	UDPHop   int    `json:"udpHop,omitempty"`
	// RawPorts is the range of TCP ports for packets that belong to no connection, "20480-20495", and RawFlags
	// the flags they carry: "PA", "A" or "mixed". Both ends need the same range.
	RawPorts string `json:"rawPorts,omitempty"`
	RawFlags string `json:"rawFlags,omitempty"`
	// PingMbit is how fast ping may send, since a flood of it draws attention; 0 leaves ping out.
	PingMbit int `json:"pingMbit,omitempty"`
	// Backups name the tunnels of the same process that take the users of this entry while it is down, best first.
	Backups []string `json:"backups,omitempty"`
	// Status is a file the tunnel keeps writing its state to; OwnCertificate is passed on in it.
	Status         string `json:"status,omitempty"`
	OwnCertificate bool   `json:"ownCertificate,omitempty"`
}

// Load reads the file of one end.
func Load(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	c = c.withDefaults()
	return c, c.Validate()
}

func (c Config) withDefaults() Config {
	if c.Connections == 0 {
		c.Connections = defaultConnections
	}
	return c
}

// Validate says what is missing before anything is opened.
func (c Config) Validate() error {
	if len(c.Secret) < minSecret {
		return fmt.Errorf("the secret needs at least %d characters", minSecret)
	}
	if (c.Listen == "") == (c.Dial == "") {
		return errors.New("one end listens and the other dials: set listen or dial")
	}
	for _, p := range c.Paths {
		if p != pathHTTPS && p != pathUDP && p != pathPing && p != pathRaw {
			return fmt.Errorf("unknown path %q", p)
		}
	}
	for _, way := range c.Off {
		if !slices.Contains(wayNames[:], way) {
			return fmt.Errorf("unknown way %q", way)
		}
	}
	if !slices.ContainsFunc(wayNames[:], c.uses) {
		return errors.New("the tunnel has no path: every way is off or not set up")
	}
	if host, _, _ := net.SplitHostPort(c.BackDial); c.BackDial != "" && host == "" && !slices.ContainsFunc(aheadWays, c.uses) {
		return errors.New("only this server connects, so it needs the address of the other server")
	}
	if c.UDPPorts != "" {
		if _, _, err := c.udpRange(); err != nil {
			return err
		}
	}
	if c.RawPorts != "" {
		if first, last, err := ParsePorts(c.RawPorts); err != nil || last-first >= maxRawPorts {
			return fmt.Errorf("rawPorts %q has to be a range of 1 to %d ports such as 20480-20495", c.RawPorts, maxRawPorts)
		}
	}
	if _, ok := rawAcks[c.RawFlags]; !ok {
		return fmt.Errorf("rawFlags %q is not PA, A or mixed", c.RawFlags)
	}
	for _, a := range c.CDNAddresses {
		if _, err := netip.ParseAddr(a); err != nil {
			return fmt.Errorf("the address %q of the CDN is not an IP address", a)
		}
	}
	if c.PingMbit < 0 || c.PingMbit > maxPingMbit {
		return fmt.Errorf("pingMbit must be 0 to %d", maxPingMbit)
	}
	if c.UDPHop < 0 {
		return errors.New("udpHop cannot be negative")
	}
	if c.Listen != "" && (c.answersHTTPS() || c.uses(pathBackup)) && (c.Cert == "" || c.Key == "") {
		return errors.New("the end that listens needs a certificate and its key")
	}
	if c.Dial != "" && (c.uses(pathHTTPS) || c.uses(pathBackup)) {
		if c.Domain == "" {
			return errors.New("the end that dials needs the domain of the other")
		}
		if c.Connections < 1 || c.Connections > maxConnections {
			return fmt.Errorf("connections must be 1 to %d", maxConnections)
		}
		if c.RotateMB < 0 {
			return errors.New("rotateMB cannot be negative")
		}
	}
	if c.BackupListen != "" && c.Listen == "" || c.BackupDial != "" && c.Dial == "" {
		return errors.New("a backup port needs the first port at the same end")
	}
	if c.BackListen != "" && c.Dial == "" || c.BackDial != "" && c.Listen == "" {
		return errors.New("backListen belongs to the end that dials and backDial to the end that listens")
	}
	if c.BackListen != "" && c.uses(pathBack) && (c.Cert == "" || c.Key == "") {
		return errors.New("the end that is dialled in turn needs a certificate and its key")
	}
	if len(c.Forwards) == 0 {
		return errors.New("the tunnel forwards no port")
	}
	for i, f := range c.Forwards {
		addr := f.Target
		if c.Entry {
			addr = f.Listen
		}
		if _, _, err := net.SplitHostPort(addr); err != nil {
			return fmt.Errorf("forward %d: %w", i+1, err)
		}
	}
	return nil
}

func (c Config) bothWays() bool { return c.BackListen+c.BackDial != "" }

// answersHTTPS says whether the first port has to be open, which a CDN needs as well.
func (c Config) answersHTTPS() bool { return c.uses(pathHTTPS) || c.uses(pathCDN) }

// aheadWays are opened by the end that dials, and the two others by the end that otherwise listens.
var aheadWays = []string{pathHTTPS, pathBackup, pathCDN, pathUDP, pathRaw, pathPing}

func (c Config) uses(way string) bool {
	path, ready := way, true
	switch way {
	case pathCDN:
		path, ready = pathHTTPS, c.CDN != ""
	case pathBack:
		path, ready = pathHTTPS, c.bothWays()
	case pathBackup:
		path, ready = pathHTTPS, c.BackupListen+c.BackupDial != ""
	case pathPingBack:
		path, ready = pathPing, c.bothWays() && c.PingMbit > 0
	case pathUDP:
		ready = c.UDPPorts != ""
	case pathPing:
		ready = c.PingMbit > 0
	case pathRaw:
		ready = c.RawPorts != ""
	}
	return ready && !slices.Contains(c.Off, way) && (len(c.Paths) == 0 || slices.Contains(c.Paths, path))
}

func (c Config) udpRange() (first, count int, err error) {
	first, last, err := ParseUDPPorts(c.UDPPorts)
	return first, last - first + 1, err
}

// ParseUDPPorts reads a range of UDP ports that a tunnel may open.
func ParseUDPPorts(s string) (first, last int, err error) {
	if first, last, err = ParsePorts(s); err != nil {
		return 0, 0, fmt.Errorf("udpPorts: %w", err)
	}
	return first, last, nil
}

// ParsePorts reads a range of ports such as 20000-21023, 1024 at most.
func ParsePorts(s string) (first, last int, err error) {
	if n, err := fmt.Sscanf(s, "%d-%d", &first, &last); n != 2 || err != nil {
		return 0, 0, fmt.Errorf("%q is not a range such as 20000-21023", s)
	}
	if first < 1 || last > 65535 || last < first || last-first >= maxPorts {
		return 0, 0, fmt.Errorf("%q has to be 1 to %d ports", s, maxPorts)
	}
	return first, last, nil
}

func (c Config) hop() int {
	if c.UDPHop == 0 {
		return defaultHop
	}
	return c.UDPHop
}
