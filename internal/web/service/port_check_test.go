package service

import (
	"reflect"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/portcheck"
)

func TestPortOwnersNamesLocalTCPInboundsAndTheSubscriptionAndPanelPorts(t *testing.T) {
	node := 7
	inbounds := []*model.Inbound{
		{Port: 443, Remark: "VLESS-443", Tag: "inbound-443", Protocol: model.VLESS},
		{Port: 2053, Tag: "inbound-2053", Protocol: model.Trojan},
		{Port: 8443, Remark: "Hy2", Protocol: model.Hysteria},
		{Port: 2083, Remark: "OnNode", Protocol: model.VLESS, NodeID: &node},
		{Port: 8080, Remark: "SS", Protocol: model.Shadowsocks, Settings: `{"network":"tcp,udp"}`},
	}
	got := portOwners(inbounds, 2087, 2096, true)
	want := map[int][]portcheck.Owner{
		443:  {{Kind: "inbound", Name: "VLESS-443"}},
		2053: {{Kind: "inbound", Name: "inbound-2053"}},
		8080: {{Kind: "inbound", Name: "SS"}},
		2087: {{Kind: "panel", Name: "panel"}},
		2096: {{Kind: "subscription", Name: "subscription"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("portOwners = %+v, want %+v", got, want)
	}
}

func TestPortOwnersLeavesOutTheSubscriptionPortWhileTheServerIsOff(t *testing.T) {
	got := portOwners(nil, 2087, 2096, false)
	if _, held := got[2096]; held {
		t.Fatalf("a disabled subscription server holds no port, got %+v", got)
	}
}
