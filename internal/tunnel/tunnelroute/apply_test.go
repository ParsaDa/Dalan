package tunnelroute

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/xtls/xray-core/infra/conf"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/carrier"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func buildWithXray(t *testing.T, cfg *xray.Config) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	var parsed conf.Config
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("xray rejected config JSON: %v\n%s", err, raw)
	}
	if _, err := parsed.Build(); err != nil {
		t.Fatalf("xray rejected config: %v\n%s", err, raw)
	}
}

func TestApplyKeepsTunnelRulesAheadOfOperatorRulesAndSkipsDisabledTunnels(t *testing.T) {
	routing := `{"rules":[{"type":"field","network":"tcp,udp","outboundTag":"blocked"}]}`
	outbounds := `[{"tag":"direct","protocol":"freedom"}]`
	enabled := backpackEnd(model.TunnelRoleBridge)
	enabled.ExitOutbound = "warp"
	disabled := enabled
	disabled.Name, disabled.Enable = "b", false

	cfg := &xray.Config{RouterConfig: []byte(routing), OutboundConfigs: []byte(outbounds)}
	if err := Apply(cfg, []model.ServerTunnel{enabled, disabled}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	var got struct {
		Rules []struct {
			InboundTag  []string `json:"inboundTag"`
			OutboundTag string   `json:"outboundTag"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(cfg.RouterConfig, &got); err != nil {
		t.Fatalf("routing: %v", err)
	}
	var order []string
	for _, r := range got.Rules {
		order = append(order, r.OutboundTag)
	}
	if !slices.Equal(order, []string{speedtestOutboundTag, quicRefusedTag, "warp", "blocked"}) {
		t.Fatalf("rules = %+v, want the tunnel rules (speed test, QUIC, then to warp) first, then the operator rule", got.Rules)
	}
	if want := []string{"tunnel-bp-de1-relay", "tunnel-bp-de1-relay-socks"}; !slices.Equal(got.Rules[2].InboundTag, want) {
		t.Fatalf("tunnel rule matches %v, want %v", got.Rules[2].InboundTag, want)
	}

	untouched := &xray.Config{RouterConfig: []byte(routing), OutboundConfigs: []byte(outbounds)}
	if err := Apply(untouched, []model.ServerTunnel{disabled}); err != nil {
		t.Fatalf("Apply disabled: %v", err)
	}
	if string(untouched.RouterConfig) != routing || string(untouched.OutboundConfigs) != outbounds {
		t.Fatalf("a disabled tunnel changed the config: %s %s", untouched.RouterConfig, untouched.OutboundConfigs)
	}
}

func TestATunnelOfTheRemovedXrayEngineAddsNothing(t *testing.T) {
	original := `[{"tag":"direct","protocol":"freedom"}]`
	for _, engine := range []string{"xray", ""} {
		xrayRow := backpackEnd(model.TunnelRolePortal)
		xrayRow.Engine = engine
		cfg := &xray.Config{OutboundConfigs: []byte(original)}
		if err := Apply(cfg, []model.ServerTunnel{xrayRow}); err != nil {
			t.Fatalf("Apply with engine %q: %v", engine, err)
		}
		if string(cfg.OutboundConfigs) != original || len(cfg.InboundConfigs) != 0 || len(cfg.RouterConfig) != 0 {
			t.Fatalf("a leftover %q tunnel changed the config: %s", engine, cfg.OutboundConfigs)
		}
	}
}

func backpackEnd(role string) model.ServerTunnel {
	return model.ServerTunnel{
		Id: 3, Name: "bp-de1", Role: role, Engine: model.TunnelEngineBackpack, Enable: true,
		Address: "203.0.113.10", Port: 8443, UUID: "8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10",
		Transport: "tcpmux", RelayPort: 63500,
	}
}

func parsedOutbounds(t *testing.T, cfg *xray.Config) []map[string]any {
	t.Helper()
	var out []map[string]any
	if err := json.Unmarshal(cfg.OutboundConfigs, &out); err != nil {
		t.Fatalf("outbounds: %v", err)
	}
	return out
}

func parsedRules(t *testing.T, cfg *xray.Config) []map[string]any {
	t.Helper()
	var routing struct {
		Rules []map[string]any `json:"rules"`
	}
	if err := json.Unmarshal(cfg.RouterConfig, &routing); err != nil {
		t.Fatalf("routing: %v", err)
	}
	return routing.Rules
}

func TestABackpackEntryEndBecomesATunnelOutboundThroughItsLoopbackRelay(t *testing.T) {
	end := backpackEnd(model.TunnelRolePortal)
	end.RouteInbounds = []string{"in-443"}
	cfg := &xray.Config{OutboundConfigs: []byte(`[{"tag":"direct","protocol":"freedom"}]`)}
	if err := Apply(cfg, []model.ServerTunnel{end}); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	var found map[string]any
	for _, o := range parsedOutbounds(t, cfg) {
		if o["tag"] == PortalOutboundTag("bp-de1") {
			found = o
		}
	}
	if found == nil || found["protocol"] != "socks" {
		t.Fatalf("outbounds = %v, want a socks outbound tagged %q", parsedOutbounds(t, cfg), PortalOutboundTag("bp-de1"))
	}
	server := found["settings"].(map[string]any)
	wantUser, wantPass := backpack.RelayCredentials(end)
	if server["address"] != "127.0.0.1" || server["port"] != float64(63500) || server["user"] != wantUser || server["pass"] != wantPass {
		t.Fatalf("relay server = %v, want 127.0.0.1:63500 with the tunnel's credentials", server)
	}
	if rules := parsedRules(t, cfg); len(rules) == 0 || rules[0]["outboundTag"] != PortalOutboundTag("bp-de1") {
		t.Fatalf("rules = %v, want the inbound routed into the tunnel first", rules)
	}
	buildWithXray(t, cfg)
}

func TestABackpackExitEndAnswersOnLoopbackWithPasswordAndLeavesFromTheExitOutbound(t *testing.T) {
	end := backpackEnd(model.TunnelRoleBridge)
	cfg := &xray.Config{OutboundConfigs: []byte(`[{"tag":"direct","protocol":"freedom"}]`)}
	if err := Apply(cfg, []model.ServerTunnel{end}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(cfg.InboundConfigs) != 2 {
		t.Fatalf("inbounds = %+v, want the relay and the SOCKS door behind it", cfg.InboundConfigs)
	}
	front, relay := cfg.InboundConfigs[0], cfg.InboundConfigs[1]
	if front.Protocol != "vless" || front.Port != 63500 || string(front.Listen) != `"127.0.0.1"` {
		t.Fatalf("front = %+v, want VLESS on 127.0.0.1:63500", front)
	}
	if relay.Protocol != "socks" || relay.Port != 63500 || string(relay.Listen) != `"127.0.0.2"` {
		t.Fatalf("door = %+v, want SOCKS on 127.0.0.2:63500", relay)
	}
	var settings struct {
		Auth     string `json:"auth"`
		Accounts []struct{ User, Pass string }
	}
	if err := json.Unmarshal(relay.Settings, &settings); err != nil {
		t.Fatalf("relay settings: %v", err)
	}
	wantUser, wantPass := backpack.RelayCredentials(end)
	if settings.Auth != "password" || len(settings.Accounts) != 1 || settings.Accounts[0].User != wantUser || settings.Accounts[0].Pass != wantPass {
		t.Fatalf("relay settings = %+v, want password auth with the tunnel's credentials", settings)
	}
	rules := parsedRules(t, cfg)
	if len(rules) != 3 || rules[1]["network"] != "udp" || rules[1]["port"] != "443" || rules[2]["outboundTag"] != "direct" {
		t.Fatalf("rules = %v, want the speed-test rule, QUIC refused, then the relay's traffic leaving through direct", rules)
	}
	buildWithXray(t, cfg)
}

func TestTheExitEndLetsTheSpeedTestReachItsLoopbackResponder(t *testing.T) {
	end := backpackEnd(model.TunnelRoleBridge)
	cfg := &xray.Config{OutboundConfigs: []byte(`[{"tag":"direct","protocol":"freedom","settings":{"finalRules":[{"action":"block","ip":["127.0.0.0/8"]},{"action":"allow"}]}}]`)}
	if err := Apply(cfg, []model.ServerTunnel{end}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	rules := parsedRules(t, cfg)
	first := rules[0]
	port := fmt.Sprint(backpack.ThroughputPort(end.RelayPort))
	if first["outboundTag"] != speedtestOutboundTag || fmt.Sprint(first["port"]) != port || fmt.Sprint(first["ip"]) != "[127.0.0.1]" {
		t.Fatalf("first rule = %v, want relay traffic to 127.0.0.1:%s sent to %s: direct blocks private addresses, so the speed test got no reply", first, port, speedtestOutboundTag)
	}
	var outbounds []map[string]any
	if err := json.Unmarshal(cfg.OutboundConfigs, &outbounds); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range outbounds {
		if o["tag"] == speedtestOutboundTag && o["protocol"] == "freedom" &&
			fmt.Sprint(o["settings"]) == "map[finalRules:[map[action:allow ip:[127.0.0.1]]]]" {
			found = true
		}
	}
	if !found {
		t.Fatalf("outbounds = %v, want a freedom %q that may reach 127.0.0.1", outbounds, speedtestOutboundTag)
	}
	buildWithXray(t, cfg)
}

func TestABackpackTunnelWithoutARelayPortAndADisabledOneChangeNothing(t *testing.T) {
	legacy := backpackEnd(model.TunnelRolePortal)
	legacy.RelayPort = 0
	off := backpackEnd(model.TunnelRoleBridge)
	off.Enable = false
	original := `[{"tag":"direct","protocol":"freedom"}]`
	cfg := &xray.Config{OutboundConfigs: []byte(original)}
	if err := Apply(cfg, []model.ServerTunnel{legacy, off}); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if string(cfg.OutboundConfigs) != original || len(cfg.InboundConfigs) != 0 || len(cfg.RouterConfig) != 0 {
		t.Fatalf("config changed for tunnels with nothing to inject: outbounds %s, inbounds %d, routing %s",
			cfg.OutboundConfigs, len(cfg.InboundConfigs), cfg.RouterConfig)
	}
}

func entryTunnel(t *testing.T, name string, port int) model.ServerTunnel {
	t.Helper()
	portal, err := tunnel.NewPortal(tunnel.PortalSpec{
		Name: name, Address: "203.0.113.10", Port: port, Engine: model.TunnelEngineBackpack, Transport: "tcpmux",
	})
	if err != nil {
		t.Fatalf("NewPortal: %v", err)
	}
	return portal
}

func TestAnEntryTunnelSwitchesOutboundStatsOnSoItsTrafficCanBeCounted(t *testing.T) {
	policy := `{"levels":{"0":{"statsUserUplink":true}},"system":{"statsInboundUplink":true,"statsOutboundUplink":false,"statsOutboundDownlink":false}}`
	cfg := &xray.Config{OutboundConfigs: []byte(`[{"tag":"direct","protocol":"freedom"}]`), Policy: []byte(policy)}
	if err := Apply(cfg, []model.ServerTunnel{entryTunnel(t, "a", 8443)}); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Levels map[string]map[string]bool `json:"levels"`
		System map[string]bool            `json:"system"`
	}
	if err := json.Unmarshal(cfg.Policy, &got); err != nil {
		t.Fatalf("policy: %v", err)
	}
	if !got.System["statsOutboundUplink"] || !got.System["statsOutboundDownlink"] || !got.System["statsInboundUplink"] {
		t.Fatalf("system policy = %v, want outbound stats on and the rest kept", got.System)
	}
	if !got.Levels["0"]["statsUserUplink"] {
		t.Fatalf("levels = %v, want the operator's level policy kept", got.Levels)
	}

	exit := entryTunnel(t, "b", 8444)
	exit.Role = model.TunnelRoleBridge
	untouched := &xray.Config{OutboundConfigs: []byte(`[{"tag":"direct","protocol":"freedom"}]`), Policy: []byte(policy)}
	if err := Apply(untouched, []model.ServerTunnel{exit}); err != nil {
		t.Fatal(err)
	}
	if string(untouched.Policy) != policy {
		t.Fatalf("an exit end changed the policy: %s", untouched.Policy)
	}
}

func TestRakhshRelayMakesAnEntryTunnelRoutable(t *testing.T) {
	entry := model.ServerTunnel{Name: "r1", Role: model.TunnelRolePortal, Engine: model.TunnelEngineRakhsh, Enable: true}
	if Routable(entry) {
		t.Fatal("a Rakhsh entry tunnel with no relay port is an outbound")
	}
	entry.RelayPort = 63500
	if !Routable(entry) {
		t.Fatal("a Rakhsh entry tunnel with a relay port is not an outbound")
	}
}

func TestTheOutboundOfATunnelDialsTheRelayWhereItsEngineReachesTheExit(t *testing.T) {
	ctunnel := func(transport string, options map[string]any) model.ServerTunnel {
		return model.ServerTunnel{
			Name: "t1", Engine: model.TunnelEngineCTunnel, Transport: transport, Enable: true,
			Port: 24001, RelayPort: 63500, UUID: "token", Options: options,
		}
	}
	direct := func(carrier, local, peer string) model.ServerTunnel {
		return model.ServerTunnel{
			Name: "t1", Engine: model.TunnelEngineBackpack, Mode: model.TunnelModeDirect, Enable: true,
			Port: 24001, RelayPort: 63500, UUID: "token",
			Options: map[string]any{"carrier": carrier, "local_ip": local, "peer_ip": peer},
		}
	}
	for _, tc := range []struct {
		name            string
		entry, exit     model.ServerTunnel
		address         string
		exitAnswersThat bool
	}{
		{"C-Tunnel with an interface", ctunnel("game-udp", nil), ctunnel("game-udp", nil), "10.222.119.6", true},
		{"C-Tunnel port method", ctunnel("wss", nil), ctunnel("wss", nil), "127.0.0.1", false},
		{
			"C-Tunnel without its interface", ctunnel("game-udp", map[string]any{"interface": "off"}),
			ctunnel("game-udp", map[string]any{"interface": "off"}), "127.0.0.1", false,
		},
		{
			"BackPack direct", direct("masque", "10.10.5.1/30", "10.10.5.2"),
			direct("masque", "10.10.5.2/30", "10.10.5.1"), "10.10.5.2", true,
		},
		{
			"BackPack direct over pck", direct("pck", "10.10.5.1/30", "10.10.5.2"),
			direct("pck", "10.10.5.2/30", "10.10.5.1"), "127.0.0.1", false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.entry.Role, tc.exit.Role = model.TunnelRolePortal, model.TunnelRoleBridge
			cfg := &xray.Config{}
			if err := Apply(cfg, []model.ServerTunnel{tc.entry}); err != nil {
				t.Fatal(err)
			}
			var outbounds []struct {
				Tag      string
				Settings struct {
					Address string
					Port    int
				}
			}
			if err := json.Unmarshal(cfg.OutboundConfigs, &outbounds); err != nil || len(outbounds) != 1 {
				t.Fatalf("outbounds = %s, %v", cfg.OutboundConfigs, err)
			}
			if o := outbounds[0]; o.Tag != "tunnel-t1" || o.Settings.Address != tc.address || o.Settings.Port != 63500 {
				t.Fatalf("outbound = %+v, want tunnel-t1 to %s:63500", o, tc.address)
			}
			var want []carrier.Relay
			if tc.exitAnswersThat {
				want = []carrier.Relay{{Listen: tc.address + ":63500", Dial: "127.0.0.1:63500"}}
			}
			if got := Doors([]model.ServerTunnel{tc.exit}); !slices.Equal(got, want) {
				t.Fatalf("exit answers at %v, want %v", got, want)
			}
		})
	}
}

func TestTheRelayOfATunnelThatSendsRealAddressesReadsTheProxyHeader(t *testing.T) {
	exit := model.ServerTunnel{
		Name: "t1", Role: model.TunnelRoleBridge, Engine: model.TunnelEngineCTunnel, Transport: "tcp", Enable: true,
		Port: 24001, RelayPort: 63500, UUID: "token", Options: map[string]any{"realClientIp": "on"},
	}
	cfg := &xray.Config{}
	if err := Apply(cfg, []model.ServerTunnel{exit}); err != nil {
		t.Fatal(err)
	}
	if got := string(cfg.InboundConfigs[0].StreamSettings); !strings.Contains(got, `"acceptProxyProtocol":true`) {
		t.Fatalf("relay inbound stream = %s: it would read the engine's PROXY header as SOCKS", got)
	}
}

func TestRakhshRelayGetsTheSameXrayWiringAsBackpack(t *testing.T) {
	portal := model.ServerTunnel{
		Id: 7, Name: "r1", Role: model.TunnelRolePortal, Engine: model.TunnelEngineRakhsh, Enable: true,
		RelayPort: 63500, UUID: "token", RouteInbounds: []string{"in-1"},
	}
	cfg := &xray.Config{}
	if err := Apply(cfg, []model.ServerTunnel{portal}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cfg.OutboundConfigs), `"tag":"tunnel-r1"`) {
		t.Fatalf("no outbound tunnel-r1 in %s", cfg.OutboundConfigs)
	}
}
