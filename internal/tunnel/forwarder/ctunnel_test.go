package forwarder

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/engine"
)

const ctunnelSecret = "0f1e2d3c4b5a69788796a5b4c3d2e1f00f1e2d3c4b5a69788796a5b4c3d2e1f0"

func ctunnelPortal() model.ServerTunnel {
	return model.ServerTunnel{
		Name: "ir1", Role: model.TunnelRolePortal, Engine: model.TunnelEngineCTunnel, Mode: model.TunnelModeReverse,
		Address: "203.0.113.10", Port: 24001, Transport: "game-udp", EngineSecret: ctunnelSecret, Enable: true,
		ForwardPorts: []string{"27015=27015"}, Options: map[string]any{"dialerIp": "198.51.100.7"},
	}
}

func renderedCTunnel(t *testing.T, tun model.ServerTunnel) map[string]string {
	t.Helper()
	p, err := ctunnelEngine.PlanFor(tun, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	text, err := ctunnelEngine.Render(p)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if !ok || !strings.HasPrefix(v, `"`) || !strings.HasSuffix(v, `"`) {
			t.Fatalf("env line %q is not KEY=\"value\"", line)
		}
		out[k] = strings.Trim(v, `"`)
	}
	return out
}

func TestCTunnelEntryOfAReverseTunnelListensAndForwardsToTheExitsTunnelAddress(t *testing.T) {
	got := renderedCTunnel(t, ctunnelPortal())
	want := map[string]string{
		"NAME": "ir1", "DEV": "ct-ir1", "ROLE": "iran", "KIND": "game-udp",
		"LOCAL_IP": "203.0.113.10", "REMOTE_IP": "198.51.100.7",
		"TUN_LOCAL4": "10.222.119.5", "TUN_REMOTE4": "10.222.119.6",
		"PORT": "24001", "MTU": "1380", "SECRET": ctunnelSecret, "REVERSE": "1",
		"LANES": "1", "RATE_MBIT": "0", "PADDING": "16", "PROFILE": "eco", "FORWARDS": "27015=27015",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("entry env = %v\nwant       %v", got, want)
	}
}

func TestCTunnelExitDialsTheEntryAndForwardsNothing(t *testing.T) {
	bridge := ctunnelPortal()
	bridge.Role = model.TunnelRoleBridge
	got := renderedCTunnel(t, bridge)
	for key, want := range map[string]string{
		"ROLE": "kharej", "LOCAL_IP": "198.51.100.7", "REMOTE_IP": "203.0.113.10",
		"TUN_LOCAL4": "10.222.119.6", "TUN_REMOTE4": "10.222.119.5", "REVERSE": "1",
	} {
		if got[key] != want {
			t.Errorf("exit %s = %q, want %q", key, got[key], want)
		}
	}
	if _, has := got["FORWARDS"]; has {
		t.Errorf("the exit end got FORWARDS %q, but only the entry opens ports", got["FORWARDS"])
	}
}

func TestCTunnelDirectTunnelHasTheEntryDialTheExit(t *testing.T) {
	portal := ctunnelPortal()
	portal.Mode = model.TunnelModeDirect
	portal.Address = "198.51.100.7"
	portal.Options = map[string]any{"dialerIp": "203.0.113.10"}
	got := renderedCTunnel(t, portal)
	if got["REVERSE"] != "0" || got["LOCAL_IP"] != "203.0.113.10" || got["REMOTE_IP"] != "198.51.100.7" {
		t.Fatalf("direct entry = REVERSE %q, %q -> %q; want 0, 203.0.113.10 -> 198.51.100.7", got["REVERSE"], got["LOCAL_IP"], got["REMOTE_IP"])
	}
}

func TestCTunnelCarriesEachForwardedPortToItsTargetPort(t *testing.T) {
	portal := ctunnelPortal()
	portal.ForwardPorts = []string{"27015=27015", "2053=0.0.0.0:8443", "5000=5001/udp"}
	if got := renderedCTunnel(t, portal)["FORWARDS"]; got != "27015=27015 2053=8443 5000=5001" {
		t.Fatalf("FORWARDS = %q, want the listen=target pairs as plain ports", got)
	}
}

func TestCTunnelRefusesWhatItCannotCarry(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*model.ServerTunnel)
		want   string
	}{
		{"no dialer address", func(t *model.ServerTunnel) { t.Options = nil }, "public IP address of the end that dials"},
		{"name too long for the interface", func(t *model.ServerTunnel) { t.Name = "elevenchars" }, "1-10 characters"},
		{"name with a capital", func(t *model.ServerTunnel) { t.Name = "Ir1" }, "1-10 characters"},
		{"forward listening on loopback only", func(t *model.ServerTunnel) { t.ForwardPorts = []string{"127.0.0.1:2053=2053"} }, "every address"},
		{"forward to another host", func(t *model.ServerTunnel) { t.ForwardPorts = []string{"443=10.0.0.5:443"} }, "tunnel address of the exit"},
		{"forward of the tunnel's own port", func(t *model.ServerTunnel) { t.ForwardPorts = []string{"24001=24001"} }, "the tunnel's own port"},
		{"the same port forwarded twice", func(t *model.ServerTunnel) { t.ForwardPorts = []string{"443=443", "443=8443"} }, "forwarded twice"},
		{"secret that is not 64 hex digits", func(t *model.ServerTunnel) { t.EngineSecret = "s3cret" }, "64 hex"},
		{"a tunnel with a relay", func(t *model.ServerTunnel) { t.RelayPort = 63500 }, "carries no Xray relay"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tun := ctunnelPortal()
			c.mutate(&tun)
			err := Validate(tun)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Validate = %v, want an error containing %q", err, c.want)
			}
		})
	}
}

func TestCTunnelOffersEveryCurrentMethodOfItsEngineInBothDirections(t *testing.T) {
	var ids []string
	for _, tr := range ctunnelEngine.Transports {
		ids = append(ids, tr.ID)
		if !tr.Reverse || !tr.Direct {
			t.Errorf("%s is not offered in both directions", tr.ID)
		}
	}
	want := "game-udp game-fec game-dup game-dtls game-kcp wg-stealth rudp-fec faketcp icmp stealth-tcp stealth-ws " +
		"tcp tcpmux pck ws wsmux wss wssmux udp udpmux"
	if got := strings.Join(ids, " "); got != want {
		t.Fatalf("transports = %q\nwant        %q", got, want)
	}
}

func TestCTunnelPortMethodsNeedNoInterfaceAndTakeTheDirectionFromTheirFlags(t *testing.T) {
	for _, transport := range []string{"tcp", "tcpmux", "pck", "ws", "wsmux", "wss", "wssmux", "udp", "udpmux", "game-kcp"} {
		t.Run(transport, func(t *testing.T) {
			reverse := ctunnelPortal()
			reverse.Transport = transport
			got := renderedCTunnel(t, reverse)
			if got["REVERSE"] != "1" || got["MTU"] != "0" || got["PADDING"] != "0" || got["KIND"] != transport {
				t.Errorf("reverse env = %v", got)
			}
			if _, has := got["DIRECT_L4"]; has {
				t.Errorf("a reverse tunnel got DIRECT_L4=%q", got["DIRECT_L4"])
			}
			direct := reverse
			direct.Mode, direct.Address = model.TunnelModeDirect, "198.51.100.7"
			direct.Options = map[string]any{"dialerIp": "203.0.113.10"}
			got = renderedCTunnel(t, direct)
			if got["REVERSE"] != "0" || got["DIRECT_L4"] != "1" {
				t.Errorf("direct env has REVERSE=%q DIRECT_L4=%q, want 0 and 1", got["REVERSE"], got["DIRECT_L4"])
			}
		})
	}
}

func TestCTunnelIcmpTunnelHasNoPort(t *testing.T) {
	tun := ctunnelPortal()
	tun.Transport = "icmp"
	got := renderedCTunnel(t, tun)
	if got["PORT"] != "0" || got["MTU"] != "1380" || got["PADDING"] != "16" {
		t.Fatalf("icmp env = PORT %q MTU %q PADDING %q, want 0, 1380, 16", got["PORT"], got["MTU"], got["PADDING"])
	}
}

func TestCTunnelCommandsRunTheKernelHelperBesideTheEngine(t *testing.T) {
	sup := ctunnelEngine.NewSupervisor("/opt/x-ui/bin/ctunnel", "/etc/x-ui/tunnels")
	if got := strings.Join(sup.Before("ir1"), " "); got != "/opt/x-ui/bin/ctunnel-kernel.sh up ir1" {
		t.Errorf("before = %q", got)
	}
	if got := strings.Join(sup.After("ir1"), " "); got != "/opt/x-ui/bin/ctunnel-kernel.sh down ir1" {
		t.Errorf("after = %q", got)
	}
	if got := strings.Join(sup.Args("/etc/x-ui/tunnels/ir1.env"), " "); got != "-config /etc/x-ui/tunnels/ir1.env" {
		t.Errorf("args = %q", got)
	}
	if !slicesContain(sup.Env, "CT_DIR=/etc/x-ui") {
		t.Errorf("env = %v, want CT_DIR so the helper reads <dir>/tunnels/<name>.env", sup.Env)
	}
}

func slicesContain(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestCTunnelAssetNamesTheOfflineBundleOfEachProcessor(t *testing.T) {
	for arch, want := range map[string]string{"amd64": "amd64", "arm64": "arm64", "arm": "armv7"} {
		a, err := ctunnelAsset("v2.1.1", arch)
		if err != nil {
			t.Fatal(err)
		}
		if a.Name != "ctunnel-offline-"+want+".zip" || a.Member != "ctunnel-engine-linux-"+want {
			t.Errorf("%s: asset = %+v", arch, a)
		}
		wantExtras := map[string]string{ctunnelKernel: ctunnelKernel, ctunnelCLI: "ctunnel-linux-" + want}
		if !maps.Equal(a.Extras, wantExtras) {
			t.Errorf("%s: extras = %v, want %v", arch, a.Extras, wantExtras)
		}
		if _, ok := ctunnelEngine.Pins[a.Name]; !ok {
			t.Errorf("%s: the pinned release has no checksum for %s", arch, a.Name)
		}
	}
	if _, err := ctunnelAsset("v2.1.1", "386"); err == nil {
		t.Fatal("a processor C-Tunnel publishes no build for was accepted")
	}
	if !slices.Equal(ctunnelEngine.Companions, []string{ctunnelKernel, ctunnelCLI}) {
		t.Errorf("companions = %v, want the kernel helper and the CLI", ctunnelEngine.Companions)
	}
}

func ctunnelBundle(t *testing.T, engineBody, kernelBody, cliBody string) []byte {
	t.Helper()
	files := map[string]string{"ctunnel-offline/ctunnel-engine-linux-amd64": engineBody, "ctunnel-offline/OFFLINE.txt": "docs"}
	if kernelBody != "" {
		files["ctunnel-offline/ctunnel-kernel.sh"] = kernelBody
	}
	if cliBody != "" {
		files["ctunnel-offline/ctunnel-linux-amd64"] = cliBody
	}
	return zipOf(t, files)
}

func ctunnelTestEngine(archive []byte) Engine {
	asset := Asset{
		Name: "ctunnel-offline-amd64.zip", Member: "ctunnel-engine-linux-amd64",
		Extras: map[string]string{ctunnelKernel: ctunnelKernel, ctunnelCLI: "ctunnel-linux-amd64"},
	}
	e := testEngine(asset, map[string]string{"ctunnel-offline-amd64.zip": sumOf(archive)})
	e.Companions = []string{ctunnelKernel, ctunnelCLI}
	return e
}

func TestPlaceInstallsTheEngineItsKernelHelperAndItsCLITogether(t *testing.T) {
	archive := ctunnelBundle(t, "ENGINE", "#!/bin/bash\nHELPER", "CLI")
	e := ctunnelTestEngine(archive)
	dest := filepath.Join(t.TempDir(), "bin", "ctunnel")
	if err := e.Place(engine.Release{Version: "v1.0.0", Archive: archive}, "v1.0.0", "amd64", dest); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(dest)
	want := map[string]string{dest: "ENGINE", filepath.Join(dir, ctunnelKernel): "#!/bin/bash\nHELPER", filepath.Join(dir, ctunnelCLI): "CLI"}
	for path, body := range want {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != body {
			t.Fatalf("%s = %q, %v; want %q", path, got, err, body)
		}
		if info, _ := os.Stat(path); info.Mode().Perm()&0o100 == 0 {
			t.Errorf("%s is not executable", path)
		}
	}
	if got := e.InstalledVersion(dest); got != "v1.0.0" {
		t.Errorf("installed version = %q", got)
	}
}

func TestPlaceWritesNothingWhenTheBundleLacksAHelper(t *testing.T) {
	for name, archive := range map[string][]byte{
		ctunnelKernel: ctunnelBundle(t, "ENGINE", "", "CLI"),
		ctunnelCLI:    ctunnelBundle(t, "ENGINE", "HELPER", ""),
	} {
		e := ctunnelTestEngine(archive)
		dest := filepath.Join(t.TempDir(), "bin", "ctunnel")
		err := e.Place(engine.Release{Version: "v1.0.0", Archive: archive}, "v1.0.0", "amd64", dest)
		if err == nil || !strings.Contains(err.Error(), "ctunnel") {
			t.Fatalf("without %s: Place = %v, want an error naming the missing file", name, err)
		}
		entries, _ := os.ReadDir(filepath.Dir(dest))
		if len(entries) != 0 {
			t.Fatalf("without %s: %d files were written, want none", name, len(entries))
		}
	}
}

func TestRollbackPutsBackTheEngineAndEveryHelperTogether(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "bin", "ctunnel")
	dir := filepath.Dir(dest)
	for i, body := range []string{"one", "two"} {
		archive := ctunnelBundle(t, "ENGINE-"+body, "HELPER-"+body, "CLI-"+body)
		e := ctunnelTestEngine(archive)
		sums := []byte(sumOf(archive) + "  ctunnel-offline-amd64.zip\n")
		if err := e.Place(engine.Release{Archive: archive, Sums: sums}, "v1.0."+string(rune('0'+i)), "amd64", dest); err != nil {
			t.Fatal(err)
		}
	}
	if err := ctunnelTestEngine(nil).Rollback(dest); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{dest: "ENGINE-one", filepath.Join(dir, ctunnelKernel): "HELPER-one", filepath.Join(dir, ctunnelCLI): "CLI-one"}
	for path, body := range want {
		if got, _ := os.ReadFile(path); string(got) != body {
			t.Errorf("%s = %q after rollback, want %q", path, got, body)
		}
	}
}

func TestCTunnelPreflightNamesWhatThisServerLacks(t *testing.T) {
	has := func(tools ...string) func(string) bool {
		return func(name string) bool { return slicesContain(tools, name) }
	}
	offline := func(tools []string) error {
		return errors.New("C-Tunnel needs " + strings.Join(tools, " and ") + " on this server, and installing it failed")
	}
	cases := []struct {
		name      string
		euid      int
		have      func(string) bool
		tun       bool
		transport string
		want      string
	}{
		{"not root", 1000, has("ip", "iptables", "bash"), true, "game-udp", "as root"},
		{"no iptables", 0, has("ip", "bash"), true, "game-udp", "iptables"},
		{"no ip command", 0, has("iptables", "bash"), true, "icmp", "ip"},
		{"no tun device", 0, has("ip", "iptables", "bash"), false, "stealth-tcp", "/dev/net/tun"},
		{"no bash", 0, has("ip", "iptables"), true, "game-udp", "bash"},
		{"everything there", 0, has("ip", "iptables", "bash"), true, "game-udp", ""},
		{"a port method needs only bash, as in a container", 0, has("bash"), false, "tcpmux", ""},
		{"a port method still needs root", 1000, has("bash"), false, "tcpmux", "as root"},
	}
	for _, c := range cases {
		err := ctunnelPreflight(c.transport, c.euid, c.have, c.tun, offline)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: err = %v, want one naming %q", c.name, err, c.want)
		}
	}
}

func TestCTunnelPreflightInstallsTheToolsItLacks(t *testing.T) {
	cases := []struct {
		name      string
		have      []string
		transport string
		want      []string
	}{
		{"a fresh server without iptables", []string{"bash", "ip"}, "game-udp", []string{"iptables"}},
		{"a minimal image without ip or iptables", []string{"bash"}, "wg-stealth", []string{"ip", "iptables"}},
		{"a port method asks only for bash", []string{"iptables"}, "tcpmux", []string{"bash"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			have := slices.Clone(c.have)
			var asked []string
			install := func(tools []string) error {
				asked = tools
				have = append(have, tools...)
				return nil
			}
			if err := ctunnelPreflight(c.transport, 0, func(n string) bool { return slices.Contains(have, n) }, true, install); err != nil {
				t.Fatalf("preflight = %v, want the missing tools installed", err)
			}
			if !slices.Equal(asked, c.want) {
				t.Fatalf("installed %q, want %q", asked, c.want)
			}
		})
	}
}

func TestCatalogTellsTheFormsWhichEnginesHaveNoRelay(t *testing.T) {
	got := map[string]bool{}
	for _, e := range Catalog() {
		got[e.ID] = e.Relayless
	}
	if got[model.TunnelEngineCTunnel] != true || got[model.TunnelEngineCarrier] != false {
		t.Fatalf("relayless by engine = %v, want ctunnel true and carrier false", got)
	}
}

func TestCTunnelSniReachesTheWebSocketMethodsAndNoOthers(t *testing.T) {
	render := func(transport, sni string) (map[string]string, error) {
		tun := ctunnelPortal()
		tun.Transport = transport
		tun.Options = map[string]any{"dialerIp": "198.51.100.7", "sni": sni}
		p, err := ctunnelEngine.PlanFor(tun, t.TempDir())
		if err != nil {
			return nil, err
		}
		text, err := ctunnelEngine.Render(p)
		if err != nil {
			return nil, err
		}
		out := map[string]string{}
		for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
			k, v, _ := strings.Cut(line, "=")
			out[k] = strings.Trim(v, `"`)
		}
		return out, nil
	}
	for _, transport := range []string{"ws", "wsmux", "wss", "wssmux"} {
		got, err := render(transport, "cdn.example.com")
		if err != nil || got["SNI"] != "cdn.example.com" {
			t.Errorf("%s: SNI = %q, err = %v, want cdn.example.com", transport, got["SNI"], err)
		}
		if got, err := render(transport, ""); err != nil || got["SNI"] != "" {
			t.Errorf("%s with no name: SNI = %q, err = %v, want none", transport, got["SNI"], err)
		}
	}
	if _, err := render("tcp", "cdn.example.com"); err == nil || !strings.Contains(err.Error(), "ws, wsmux, wss and wssmux") {
		t.Errorf("a name on tcp: err = %v, want one naming the WebSocket methods", err)
	}
	for _, bad := range []string{"bad host", "-x.com", "a..b", "x.com/path", strings.Repeat("a", 254)} {
		if _, err := render("wss", bad); err == nil || !strings.Contains(err.Error(), "host name") {
			t.Errorf("sni %q: err = %v, want a host name refusal", bad, err)
		}
	}
}
