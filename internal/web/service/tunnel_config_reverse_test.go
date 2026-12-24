package service

import (
	"reflect"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestReverseTunnelsMadeWithConfigsAreFoundByTheirReverseTag(t *testing.T) {
	svc := newTunnelDB(t)
	node := 7
	rows := []model.Inbound{
		{Tag: "in-443", Remark: "Germany", Port: 443, Protocol: model.VLESS, Enable: true, Settings: `{"clients":[
			{"id":"a","email":"user","enable":true},
			{"id":"b","email":"ir","enable":true,"reverse":{"tag":" rev-ir "}},
			{"id":"c","email":"off","enable":false,"reverse":{"tag":"rev-off"}}]}`},
		{Tag: "in-node", Port: 444, Protocol: model.VLESS, Enable: true, NodeID: &node, Settings: `{"clients":[{"id":"d","email":"far","reverse":{"tag":"rev-far"}}]}`},
	}
	if err := database.GetDB().Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Create(&model.OutboundTraffics{Tag: "rev-ir", Up: 10, Down: 20}).Error; err != nil {
		t.Fatal(err)
	}
	template := `{"outbounds":[
		{"tag":"direct","protocol":"freedom"},
		{"tag":"plain","protocol":"vless","settings":{"address":"192.0.2.1","port":443,"id":"x"}},
		{"tag":"to-a","protocol":"vless","settings":{"address":"192.0.2.2","port":443,"id":"x","reverse":{"tag":"back-a"}}},
		{"tag":"to-b","protocol":"vless","settings":{"vnext":[{"address":"2001:db8::1","port":8443,"users":[{"id":"x","reverse":{"tag":"back-b"}}]}]}}]}`
	if err := (&SettingService{}).saveSetting("xrayTemplateConfig", template); err != nil {
		t.Fatal(err)
	}

	got, err := svc.ConfigReverseTunnels()
	if err != nil {
		t.Fatal(err)
	}
	want := []ConfigReverseTunnel{
		{Tag: "rev-ir", Role: "portal", Enable: true, State: "unknown", InboundId: rows[0].Id, InboundTag: "in-443", InboundRemark: "Germany", ClientEmail: "ir", Up: 10, Down: 20},
		{Tag: "rev-off", Role: "portal", State: "unknown", InboundId: rows[0].Id, InboundTag: "in-443", InboundRemark: "Germany", ClientEmail: "off"},
		{Tag: "rev-far", Role: "portal", Enable: true, State: "unknown", InboundId: rows[1].Id, InboundTag: "in-node", NodeId: 7, ClientEmail: "far"},
		{Tag: "back-a", Role: "bridge", Enable: true, State: "unknown", OutboundTag: "to-a", Address: "192.0.2.2:443"},
		{Tag: "back-b", Role: "bridge", Enable: true, State: "unknown", OutboundTag: "to-b", Address: "[2001:db8::1]:8443"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reverse tunnels:\n got %+v\nwant %+v", got, want)
	}
}
