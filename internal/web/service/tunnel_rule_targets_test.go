package service

import (
	"encoding/json"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/tunnelroute"
)

// The panel's own traffic and a master's rule may leave through a tunnel, so its outbound must exist
// before those rules are resolved, and its own inbound rule must still win over a master's catch-all.
func TestRulesBuiltByThePanelCanTargetATunnel(t *testing.T) {
	newTunnelDB(t)
	db := database.GetDB()
	entry := model.ServerTunnel{
		Name: "de", Role: model.TunnelRolePortal, Engine: model.TunnelEngineBackpack, Enable: true,
		Address: "203.0.113.10", Port: 8443, UUID: "8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10", Transport: "tcpmux", RelayPort: 63500,
		RouteInbounds: []string{"in-443"},
	}
	if err := db.Create(&entry).Error; err != nil {
		t.Fatal(err)
	}
	tag := tunnelroute.PortalOutboundTag("de")
	if err := db.Create(&model.MasterRouting{
		MasterGuid: "m1", Rules: `[{"type":"field","network":"tcp,udp","outboundTag":"` + tag + `"}]`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := (&SettingService{}).saveSetting("panelOutbound", tag); err != nil {
		t.Fatal(err)
	}

	cfg, err := (&XrayService{}).GetXrayConfig()
	if err != nil {
		t.Fatal(err)
	}
	var routing struct {
		Rules []struct {
			InboundTag  []string `json:"inboundTag"`
			OutboundTag string   `json:"outboundTag"`
			Network     string   `json:"network"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(cfg.RouterConfig, &routing); err != nil {
		t.Fatal(err)
	}
	at := map[string]int{}
	for i, rule := range routing.Rules {
		switch {
		case rule.OutboundTag != tag:
		case rule.Network != "":
			at["master"] = i + 1
		case len(rule.InboundTag) == 1:
			at[rule.InboundTag[0]] = i + 1
		}
	}
	if at[PanelEgressInboundTag] == 0 || at["in-443"] == 0 || at["master"] == 0 {
		t.Fatalf("rules to %s at %v, want the panel's, the inbound's and the master's in %s", tag, at, cfg.RouterConfig)
	}
	if at["master"] < at["in-443"] {
		t.Fatalf("master rule %d comes before the tunnel's own rule %d", at["master"], at["in-443"])
	}
}
