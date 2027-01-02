package service

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/tunnelroute"
	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const reversePortalSettings = `{"clients":[{"id":"u","email":"user"},{"id":"b","email":"bridge","enable":true,"reverse":{"tag":"grday0"}}],"decryption":"none"}`

func reverseExitConfig() *xray.Config {
	return &xray.Config{
		InboundConfigs: []xray.InboundConfig{
			{Port: 443, Protocol: "vless", Tag: "in-443", Settings: json_util.RawMessage(reversePortalSettings)},
		},
		OutboundConfigs: json_util.RawMessage(`[{"tag":"direct","protocol":"freedom"}]`),
		RouterConfig:    json_util.RawMessage(`{"rules":[]}`),
	}
}

func firstRuleOf(t *testing.T, cfg *xray.Config) map[string]any {
	t.Helper()
	var routing struct {
		Rules []map[string]any `json:"rules"`
	}
	if err := json.Unmarshal(cfg.RouterConfig, &routing); err != nil {
		t.Fatal(err)
	}
	if len(routing.Rules) == 0 {
		t.Fatal("no rule was added, so this traffic goes straight out")
	}
	return routing.Rules[0]
}

func TestTrafficOfThePanelNodesAndMtprotoCanLeaveThroughAReverseTag(t *testing.T) {
	for name, tc := range map[string]struct {
		inject  func(cfg *xray.Config)
		inbound string
	}{
		"panel": {func(cfg *xray.Config) { injectPanelEgress(cfg, "grday0") }, PanelEgressInboundTag},
		"node": {func(cfg *xray.Config) {
			injectNodeEgresses(cfg, []*model.Node{{Id: 3, Enable: true, OutboundTag: "grday0"}})
		}, NodeEgressInboundTag(3)},
		"mtproto": {func(cfg *xray.Config) {
			injectMtprotoEgress(cfg, &model.Inbound{Tag: "in-mt", Settings: `{"routeThroughXray":true,"routeXrayPort":61000,"outboundTag":"grday0"}`})
		}, "in-mt"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := reverseExitConfig()
			tc.inject(cfg)
			rule := firstRuleOf(t, cfg)
			if rule["outboundTag"] != "grday0" || !reflect.DeepEqual(rule["inboundTag"], []any{tc.inbound}) {
				t.Fatalf("rule = %v, want %s to leave through grday0", rule, tc.inbound)
			}
			if door := cfg.InboundConfigs[len(cfg.InboundConfigs)-1]; door.Tag != tc.inbound {
				t.Fatalf("the last inbound is %q, want the door %q", door.Tag, tc.inbound)
			}
		})
	}
}

func TestASharedRuleMayNameAReverseTagOfTheNode(t *testing.T) {
	cfg := reverseExitConfig()
	merged, err := mergeMasterRouting(cfg.RouterConfig, ruleTargets(cfg), []model.MasterRouting{{
		MasterGuid: masterA, Rules: `[{"port":"1","outboundTag":"grday0"},{"port":"2","outboundTag":"gone"}]`,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if string(merged) != `{"rules":[{"outboundTag":"grday0","port":"1"}]}` {
		t.Fatalf("merged = %s, want only the rule whose target exists", merged)
	}
}

func TestABalancerCanBeHeldOnAReverseTag(t *testing.T) {
	got, err := resolveOverrideTarget(reverseExitConfig(), "grday0")
	if err != nil || got != "grday0" {
		t.Fatalf("resolveOverrideTarget = %q, %v; want grday0", got, err)
	}
}

func TestAnEngineDownloadGoesThroughAReverseTagOfTheRunningCore(t *testing.T) {
	newTunnelDB(t)
	opened := stubEngineRouting(t, []any{map[string]any{"tag": "warp", "protocol": "wireguard"}})
	cfg := reverseExitConfig()
	if err := tunnelroute.ApplyReverseSpeedtest(cfg); err != nil {
		t.Fatal(err)
	}
	old := engineRouteConfig
	engineRouteConfig = func() *xray.Config { return cfg }
	t.Cleanup(func() { engineRouteConfig = old })

	choices, err := (&EngineRouteService{}).Choices()
	if err != nil {
		t.Fatal(err)
	}
	if last := choices[len(choices)-1]; last != (EngineRouteChoice{Via: RouteOutbound, Value: "grday0", Kind: "tunnel"}) {
		t.Fatalf("last choice = %+v, want grday0 among the tunnels", last)
	}
	got, closeRoute, err := (&EngineRouteService{}).resolve(EngineRoute{Via: RouteOutbound, Value: "grday0"})
	if err != nil {
		t.Fatal(err)
	}
	closeRoute()
	if !strings.HasPrefix(got, "socks5://grday0:") || !strings.HasSuffix(got, "@127.0.0.1:65401") {
		t.Fatalf("proxy = %q, want the door of the running core signed in as grday0", got)
	}
	if opened.chosen != nil {
		t.Fatal("a temporary core was started, which cannot reach the other end of a reverse tunnel")
	}
}

func TestOnlyUsableReverseTagsOfThisServerAreOffered(t *testing.T) {
	svc := newTunnelDB(t)
	node := 7
	rows := []model.Inbound{
		{Tag: "in-443", Port: 443, Protocol: model.VLESS, Enable: true, Settings: `{"clients":[
			{"id":"b","email":"b","enable":true,"reverse":{"tag":"on"}},
			{"id":"c","email":"c","enable":false,"reverse":{"tag":"paused"}}]}`},
		{Tag: "in-node", Port: 444, Protocol: model.VLESS, Enable: true, NodeID: &node, Settings: `{"clients":[{"id":"d","email":"d","reverse":{"tag":"of-the-node"}}]}`},
	}
	if err := database.GetDB().Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	got, err := svc.ReverseOutboundTags()
	if err != nil || !reflect.DeepEqual(got, []string{"on"}) {
		t.Fatalf("tags = %v, %v; want only the one this server can use now", got, err)
	}
}

func TestANewReverseTagIsFollowedEverywhereItIsAnExit(t *testing.T) {
	newTunnelDB(t)
	db := database.GetDB()
	client := model.Client{ID: "8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10", Email: "bridge", SubID: "s1", Enable: true, Reverse: &model.ClientReverse{Tag: "grday0"}}
	inbound := &model.Inbound{Tag: "in-443", Port: 443, Protocol: model.VLESS, Enable: true, Settings: clientsSettings(t, []model.Client{client})}
	mtproto := &model.Inbound{Tag: "in-mt", Port: 444, Protocol: model.MTProto, Settings: `{"clients":[],"outboundTag":"grday0"}`}
	node := &model.Node{Name: "de", Address: "de.example.com", Port: 443, OutboundTag: "grday0"}
	other := &model.Node{Name: "nl", Address: "nl.example.com", Port: 443, OutboundTag: "warp"}
	exit := &model.ServerTunnel{Name: "bp1", Role: model.TunnelRoleBridge, ExitOutbound: "grday0"}
	for _, row := range []any{inbound, mtproto, node, other, exit} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	clients, inbounds, settings := &ClientService{}, &InboundService{}, &SettingService{}
	if err := clients.SyncInbound(nil, inbound.Id, []model.Client{client}); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetPanelOutbound("grday0"); err != nil {
		t.Fatal(err)
	}
	if err := settings.saveSetting("xrayTemplateConfig", `{"outbounds":[
		{"tag":"direct","protocol":"freedom","streamSettings":{"sockopt":{"dialerProxy":"grday0"}}}],
		"geodata":{"outbound":"grday0"},
		"routing":{"rules":[{"type":"field","port":"1","outboundTag":"grday0"},{"type":"field","port":"2","outboundTag":"direct"}],
		"balancers":[{"tag":"b","selector":["grday0","direct"],"fallbackTag":"grday0"}]}}`); err != nil {
		t.Fatal(err)
	}

	client.Reverse = &model.ClientReverse{Tag: "germany"}
	needRestart, err := clients.UpdateByEmail(inbounds, "bridge", client, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !needRestart {
		t.Fatal("the running Xray was not asked to take the new exits")
	}

	template, err := settings.GetXrayConfigTemplate()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(template, "grday0") || strings.Count(template, `"germany"`) != 5 {
		t.Fatalf("the template still has the old tag or lost one:\n%s", template)
	}
	if got, _ := settings.GetPanelOutbound(); got != "germany" {
		t.Fatalf("panel outbound = %q, want germany", got)
	}
	for _, row := range []any{mtproto, node, other, exit} {
		if err := db.First(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if node.OutboundTag != "germany" || other.OutboundTag != "warp" || exit.ExitOutbound != "germany" {
		t.Fatalf("node = %q, other node = %q, tunnel exit = %q", node.OutboundTag, other.OutboundTag, exit.ExitOutbound)
	}
	if !strings.Contains(mtproto.Settings, `"outboundTag": "germany"`) {
		t.Fatalf("mtproto settings = %s", mtproto.Settings)
	}
}

func TestATagAnotherReverseTunnelStillCarriesIsNotMoved(t *testing.T) {
	newTunnelDB(t)
	db := database.GetDB()
	rows := []model.Inbound{
		{Tag: "a", Port: 1, Protocol: model.VLESS, Enable: true, Settings: `{"clients":[{"id":"x","email":"x","reverse":{"tag":"new"}},{"id":"y","email":"y","reverse":{"tag":"old"}}]}`},
	}
	node := &model.Node{Name: "de", Address: "de.example.com", Port: 443, OutboundTag: "old"}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(node).Error; err != nil {
		t.Fatal(err)
	}
	if changed, err := followReverseTag("old", "new"); err != nil || changed {
		t.Fatalf("followReverseTag = %v, %v; want nothing changed", changed, err)
	}
	if err := db.First(node).Error; err != nil || node.OutboundTag != "old" {
		t.Fatalf("node exit = %q, %v; want old", node.OutboundTag, err)
	}
}
