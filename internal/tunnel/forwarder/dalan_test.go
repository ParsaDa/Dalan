package forwarder

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
)

func dalanTunnel(role, mode string) model.ServerTunnel {
	return model.ServerTunnel{
		Name: "ir1", Engine: model.TunnelEngineDalan, Role: role, Mode: mode, Transport: "auto", Address: "203.0.113.10", Port: 8443,
		EngineSecret: strings.Repeat("ab", 32), RelayPort: 63500, ForwardPorts: []string{"2222=127.0.0.1:22/udp"},
		Options: map[string]any{"domain": "Tunnel.example.com"},
	}
}

func renderedDalan(t *testing.T, tun model.ServerTunnel, dir string) dalan.Config {
	t.Helper()
	p, err := dalanEngine.PlanFor(tun, dir)
	if err != nil {
		t.Fatal(err)
	}
	text, err := dalanEngine.Render(p)
	if err != nil {
		t.Fatal(err)
	}
	var c dalan.Config
	if err := json.Unmarshal([]byte(text), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func panelHasCertificateFor(t *testing.T, domain string) {
	t.Helper()
	saved := DalanCertificate
	t.Cleanup(func() { DalanCertificate = saved })
	DalanCertificate = func(name string) (string, string, bool) { return "/certs/a.pem", "/certs/a.key", name == domain }
}

func TestDalanEndsOfAReverseTunnelFitTogether(t *testing.T) {
	panelHasCertificateFor(t, "tunnel.example.com")
	dir := t.TempDir()
	secret, status := strings.Repeat("ab", 32), filepath.Join(dir, "ir1.status")
	ways := []string{"https", "udp", "raw", "ping"}
	entry := dalan.Config{
		Name: "ir1", Entry: true, Secret: secret, Listen: ":8443", Domain: "tunnel.example.com", Cert: "/certs/a.pem", Key: "/certs/a.key", Paths: ways, Status: status,
		UDPPorts: "28672-29695", RawPorts: "28672-28687", RawFlags: "PA", PingMbit: 100,
		Forwards: []dalan.Forward{{Listen: "127.0.0.1:63500", Target: "127.0.0.1:63500"}, {Listen: "0.0.0.0:2222", Target: "127.0.0.1:22", UDP: true}},
	}
	if got := renderedDalan(t, dalanTunnel(model.TunnelRolePortal, model.TunnelModeReverse), dir); !reflect.DeepEqual(got, entry) {
		t.Fatalf("entry end\n got %+v\nwant %+v", got, entry)
	}
	exit := dalan.Config{
		Name: "ir1", Secret: secret, Dial: "203.0.113.10:8443", Domain: "tunnel.example.com", Connections: 8, Paths: ways, Status: status,
		UDPPorts: "28672-29695", RawPorts: "28672-28687", RawFlags: "PA", PingMbit: 100,
		Forwards: []dalan.Forward{{Target: "127.0.0.1:63500"}, {Target: "127.0.0.1:22", UDP: true}},
	}
	if got := renderedDalan(t, dalanTunnel(model.TunnelRoleBridge, model.TunnelModeReverse), dir); !reflect.DeepEqual(got, exit) {
		t.Fatalf("exit end\n got %+v\nwant %+v", got, exit)
	}
}

func TestDalanMakesACertificateOnlyWhereItListensWithoutOne(t *testing.T) {
	files := func(tun model.ServerTunnel) map[string]string {
		p, err := dalanEngine.PlanFor(tun, "/tunnels")
		if err != nil {
			t.Fatal(err)
		}
		out, err := dalanEngine.Files(p)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	listens := dalanTunnel(model.TunnelRoleBridge, model.TunnelModeDirect)
	c := renderedDalan(t, listens, "/tunnels")
	made := files(listens)
	if !c.OwnCertificate || made[strings.TrimPrefix(c.Cert, "/tunnels/ir1")] == "" || made[strings.TrimPrefix(c.Key, "/tunnels/ir1")] == "" {
		t.Fatalf("the config reads %q and %q, the files made are %d", c.Cert, c.Key, len(made))
	}
	if made := files(dalanTunnel(model.TunnelRolePortal, model.TunnelModeDirect)); made != nil {
		t.Fatal("the end that dials was given a certificate")
	}
	panelHasCertificateFor(t, "tunnel.example.com")
	if made := files(listens); made != nil {
		t.Fatal("a certificate was made though the panel has one")
	}
}

func TestDalanWaysFollowTheMethodAndItsSwitches(t *testing.T) {
	for _, tc := range []struct {
		transport string
		options   map[string]any
		want      []string
		udp, raw  string
		ping      int
	}{
		{"auto", map[string]any{"udp": "off", "pingMbit": "50"}, []string{"https", "raw", "ping"}, "", "28672-28687", 50},
		{"auto", map[string]any{"ping": "off", "udpPorts": "30000-30009"}, []string{"https", "udp", "raw"}, "30000-30009", "30000-30009", 0},
		{"auto", map[string]any{"raw": "off", "udp": "off"}, []string{"https", "ping"}, "", "", 100},
		{"https", map[string]any{"udp": "on"}, []string{"https"}, "", "", 0},
		{"udp", nil, []string{"udp"}, "28672-29695", "", 0},
		{"raw", map[string]any{"rawPorts": "4000-4007"}, []string{"raw"}, "", "4000-4007", 0},
		{"ping", nil, []string{"ping"}, "", "", 100},
	} {
		tun := dalanTunnel(model.TunnelRolePortal, model.TunnelModeReverse)
		tun.Transport, tun.Options = tc.transport, tc.options
		c := renderedDalan(t, tun, "/tunnels")
		if !reflect.DeepEqual(c.Paths, tc.want) || c.UDPPorts != tc.udp || c.RawPorts != tc.raw || c.PingMbit != tc.ping {
			t.Errorf("%s with %v: ways %v, UDP ports %q, raw ports %q, ping %d", tc.transport, tc.options, c.Paths, c.UDPPorts, c.RawPorts, c.PingMbit)
		}
	}
}

func TestDalanSmartIsForHTTPSAndOnlyWhenAskedFor(t *testing.T) {
	for _, tc := range []struct {
		transport string
		options   map[string]any
		want      bool
	}{
		{"auto", nil, false},
		{"auto", map[string]any{"smart": "on"}, true},
		{"https", map[string]any{"smart": "on"}, true},
		{"udp", map[string]any{"smart": "on"}, false},
	} {
		for _, role := range []string{model.TunnelRolePortal, model.TunnelRoleBridge} { // both ends watch the line
			tun := dalanTunnel(role, model.TunnelModeReverse)
			tun.Transport, tun.Options = tc.transport, tc.options
			if c := renderedDalan(t, tun, "/tunnels"); c.Smart != tc.want {
				t.Errorf("%s with %v at the %s: smart %v", tc.transport, tc.options, role, c.Smart)
			}
		}
	}
}

func TestDalanBackupPortReachesBothEndsAndOnlyWithHTTPS(t *testing.T) {
	for _, tc := range []struct{ transport, listen, dial string }{{"auto", ":2083", "203.0.113.10:2083"}, {"udp", "", ""}} {
		tun := dalanTunnel(model.TunnelRolePortal, model.TunnelModeReverse)
		tun.Transport, tun.Options = tc.transport, map[string]any{"backupPort": "2083"}
		entry := renderedDalan(t, tun, "/tunnels")
		tun.Role = model.TunnelRoleBridge
		exit := renderedDalan(t, tun, "/tunnels")
		if entry.BackupListen != tc.listen || exit.BackupDial != tc.dial || entry.BackupDial+exit.BackupListen != "" {
			t.Errorf("%s: listens on %q, dials %q", tc.transport, entry.BackupListen, exit.BackupDial)
		}
	}
}

func TestDalanEndsThatDialEachOther(t *testing.T) {
	for _, tc := range []struct {
		name         string
		options      map[string]any
		listen, dial string
	}{
		{"off", nil, "", ""},
		{"the address is learned", map[string]any{"bothWays": "on"}, ":8443", ":8443"},
		{"typed", map[string]any{"bothWays": "on", "backPort": "2083", "backAddress": "De1.example.com"}, ":2083", "de1.example.com:2083"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tun := dalanTunnel(model.TunnelRolePortal, model.TunnelModeReverse)
			tun.Port, tun.Options = 8443, tc.options
			entry := renderedDalan(t, tun, "/tunnels")
			tun.Role = model.TunnelRoleBridge
			exit := renderedDalan(t, tun, "/tunnels")
			if entry.BackDial != tc.dial || exit.BackListen != tc.listen || entry.BackListen+exit.BackDial != "" {
				t.Errorf("the entry dials %q and the exit listens on %q", entry.BackDial, exit.BackListen)
			}
			if got := (exit.Cert != "") != (tc.listen != ""); got {
				t.Errorf("certificate of the exit: %q", exit.Cert)
			}
			if DalanBackPort(tun) != map[bool]int{true: 2083, false: map[bool]int{true: 8443}[tc.listen != ""]}[tc.listen == ":2083"] {
				t.Errorf("the exit keeps port %d", DalanBackPort(tun))
			}
		})
	}
}

func TestDalanCDNReachesBothEndsAndOnlyWithHTTPS(t *testing.T) {
	for transport, want := range map[string]string{"auto": "t.example.com:2083", "udp": ""} {
		for _, role := range []string{model.TunnelRolePortal, model.TunnelRoleBridge} {
			tun := dalanTunnel(role, model.TunnelModeReverse)
			tun.Transport, tun.Options = transport, map[string]any{"cdn": "T.example.com:2083"}
			if c := renderedDalan(t, tun, "/tunnels"); c.CDN != want {
				t.Errorf("%s at the %s: CDN %q, want %q", transport, role, c.CDN, want)
			}
		}
	}
}

func TestDalanTunnelsOfAServerShareOneFileThatNamesTheirBackups(t *testing.T) {
	sup := dalanEngine.NewSupervisor("/bin/x-ui", t.TempDir())
	a, b := dalanTunnel(model.TunnelRolePortal, ""), dalanTunnel(model.TunnelRolePortal, "")
	a.Id, a.Backups = 1, []int{3, 2, 9}
	b.Id, b.Name = 2, "Germany 2"
	rendered := map[string]string{}
	for _, tun := range []model.ServerTunnel{a, b} {
		text, err := sup.Render(tun)
		if err != nil {
			t.Fatal(err)
		}
		rendered[tun.FileName()] = text
	}
	text, err := sup.Join([]model.ServerTunnel{a, b}, rendered)
	if err != nil {
		t.Fatal(err)
	}
	var f dalan.File
	if err := json.Unmarshal([]byte(text), &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Tunnels) != 2 || f.Tunnels[b.FileName()].Name != "Germany 2" || !reflect.DeepEqual(f.Tunnels["ir1"].Backups, []string{b.FileName()}) {
		t.Fatalf("joined file %+v: ir1 has to name the one backup that runs here", f)
	}
}

func TestDalanRefusesWhatCannotWork(t *testing.T) {
	wants := map[string]string{
		"domain": "not a domain name", "udpPorts": "1 to 1024 ports", "backupPort": "differ from the first",
		"cdn": "not a domain name", "backPort": "is not a port", "backAddress": "not a domain name",
	}
	for key, value := range map[string]string{
		"domain": "https://a.example.com", "udpPorts": "20000-40000", "backupPort": "8443",
		"cdn": "https://a.example.com", "backPort": "70000", "backAddress": "a.example.com:443",
	} {
		tun := dalanTunnel(model.TunnelRolePortal, model.TunnelModeReverse)
		tun.Options = map[string]any{"bothWays": "on", key: value}
		if err := Validate(tun); err == nil || !strings.Contains(err.Error(), wants[key]) {
			t.Errorf("%s = %q gave %v", key, value, err)
		}
	}
}

func TestDalanReadsTheServersOfTheCDN(t *testing.T) {
	tun := dalanTunnel(model.TunnelRoleBridge, model.TunnelModeReverse)
	tun.Options = map[string]any{"cdn": "cdn.example.com", "cdnAddresses": "192.0.2.1, 192.0.2.2\n2001:db8::1"}
	if got, want := renderedDalan(t, tun, "/tunnels").CDNAddresses, []string{"192.0.2.1", "192.0.2.2", "2001:db8::1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	tun.Options["cdnAddresses"] = "cdn.example.com"
	p, err := dalanEngine.PlanFor(tun, "/tunnels")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dalanEngine.Render(p); err == nil || !strings.Contains(err.Error(), "not an IP address") {
		t.Fatalf("a name in place of an address gave %v", err)
	}
}

func TestDalanSwitchesOffSingleWaysAtBothEnds(t *testing.T) {
	both := map[string]any{"bothWays": "on", "cdn": "cdn.example.com", "backupPort": "2083"}
	for _, tc := range []struct {
		options  map[string]any
		off      []string
		ping     bool
		backPort int
	}{
		{nil, nil, true, 8443},
		{map[string]any{"https": "off", "backupWay": "off"}, []string{"https", "backup"}, true, 8443},
		{map[string]any{"httpsBack": "off", "cdnWay": "off"}, []string{"back", "cdn"}, true, 0},
		{map[string]any{"ping": "off"}, []string{"ping"}, false, 8443},
		{map[string]any{"ping": "off", "pingBack": "on"}, []string{"ping"}, true, 8443},
		{map[string]any{"pingBack": "off"}, []string{"pingBack"}, true, 8443},
	} {
		for _, role := range []string{model.TunnelRolePortal, model.TunnelRoleBridge} {
			tun := dalanTunnel(role, model.TunnelModeReverse)
			tun.Options = maps.Clone(both)
			maps.Copy(tun.Options, tc.options)
			if err := Validate(tun); err != nil {
				t.Fatalf("%v was refused: %v", tc.options, err)
			}
			c := renderedDalan(t, tun, "/tunnels")
			if !reflect.DeepEqual(c.Off, tc.off) || slices.Contains(c.Paths, "ping") != tc.ping || DalanBackPort(tun) != tc.backPort {
				t.Errorf("%v at the %s: off %v, ways %v, back port %d", tc.options, role, c.Off, c.Paths, DalanBackPort(tun))
			}
			if want := 2083; tc.options["backupWay"] != "off" && DalanBackupPort(tun) != want || tc.options["backupWay"] == "off" && DalanBackupPort(tun) != 0 {
				t.Errorf("%v: backup port %d", tc.options, DalanBackupPort(tun))
			}
		}
	}
	tun := dalanTunnel(model.TunnelRolePortal, model.TunnelModeReverse)
	tun.Transport, tun.Options = "https", map[string]any{"https": "off"}
	if err := Validate(tun); err == nil || !strings.Contains(err.Error(), "every way is off") {
		t.Errorf("a tunnel without a way gave %v", err)
	}
}
