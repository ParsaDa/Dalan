package service

import (
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

func TestATunnelMadeForANodeFillsInTheDiallingServersAddress(t *testing.T) {
	for _, tc := range []struct {
		name, engine, transport, mode, key, want string
	}{
		{"Rakhsh raw reverse: the node dials", model.TunnelEngineRakhsh, "faketcp", model.TunnelModeReverse, "peer_ip", "198.51.100.7"},
		{"Rakhsh raw direct: this server dials", model.TunnelEngineRakhsh, "faketcp", model.TunnelModeDirect, "peer_ip", "203.0.113.10"},
		{"C-Tunnel reverse: the node dials", "ctunnel", "tcpmux", model.TunnelModeReverse, "dialerIp", "198.51.100.7"},
		{"C-Tunnel direct: this server dials", "ctunnel", "tcpmux", model.TunnelModeDirect, "dialerIp", "203.0.113.10"},
		{"kernel carrier reverse: the node dials", model.TunnelEngineCarrier, "gre", model.TunnelModeReverse, "dialerIp", "198.51.100.7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTunnelDB(t)
			fakeRakhsh(t)
			fakeForwarder(t, "ctunnel", true)
			ctunnel, kernel := forwarder.CTunnelProbe, forwarder.CarrierProbe
			forwarder.CTunnelProbe = func(bool) error { return nil }
			forwarder.CarrierProbe = func() error { return nil }
			t.Cleanup(func() { forwarder.CTunnelProbe, forwarder.CarrierProbe = ctunnel, kernel })
			_, node := newFakeTunnelNode(t)
			if err := database.GetDB().Model(node).Update("public_address", "198.51.100.7").Error; err != nil {
				t.Fatal(err)
			}
			serverAddress := "203.0.113.10"
			if err := (&SettingService{}).UpdateServerProfile(ServerProfile{ServerAddress: &serverAddress}); err != nil {
				t.Fatal(err)
			}
			portal, err := svc.CreateOnNode(node.Id, tunnel.PortalSpec{
				Name: "dl1", Address: "203.0.113.10", Port: 8443, Engine: tc.engine, Transport: tc.transport, Mode: tc.mode,
				ForwardPorts: []string{"443=127.0.0.1:2096"},
			}, nil, "")
			if err != nil {
				t.Fatalf("CreateOnNode left %s empty and failed: %v", tc.key, err)
			}
			if got := portal.Options[tc.key]; got != tc.want {
				t.Fatalf("%s = %v, want %s: the panel knows which server dials, so the form need not ask", tc.key, got, tc.want)
			}
		})
	}
}
