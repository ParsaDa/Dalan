package tunnelroute

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func dnsEnd(role string) model.ServerTunnel {
	return model.ServerTunnel{
		Name: "dns-de", Role: role, Engine: model.TunnelEngineDNS, Enable: true, Transport: "both", Port: 53,
		Mode: model.TunnelModeDirect, Address: "203.0.113.7", UUID: "8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10", RelayPort: 63500,
	}
}

// ruleLines writes every rule as "inbounds network:port > outbound", in order.
func ruleLines(t *testing.T, tunnels ...model.ServerTunnel) (rules []string, cfg *xray.Config) {
	t.Helper()
	cfg = &xray.Config{OutboundConfigs: []byte(`[{"tag":"direct","protocol":"freedom"}]`)}
	if err := Apply(cfg, tunnels); err != nil {
		t.Fatal(err)
	}
	buildWithXray(t, cfg)
	var routing struct {
		Rules []struct {
			InboundTag                 []string
			Network, Port, OutboundTag string
		}
	}
	if err := json.Unmarshal(cfg.RouterConfig, &routing); err != nil {
		t.Fatal(err)
	}
	for _, r := range routing.Rules {
		rules = append(rules, strings.TrimSpace(strings.Join(r.InboundTag, ",")+" "+strings.Trim(r.Network+":"+r.Port, ":"))+" > "+r.OutboundTag)
	}
	return rules, cfg
}

func TestDNSTunnelTakesItsInboundsBeforeTheirUsualTunnel(t *testing.T) {
	usual := backpackEnd(model.TunnelRolePortal)
	usual.RouteInbounds = []string{"in-443", "in-80"}
	dns := dnsEnd(model.TunnelRolePortal)
	dns.RouteInbounds = []string{"in-443"}
	usualRule := "in-443,in-80 > " + PortalOutboundTag(usual.Name)

	for _, tc := range []struct {
		name string
		set  func(d *model.ServerTunnel)
		want []string
	}{
		{"always", func(*model.ServerTunnel) {}, []string{
			"in-443 udp:1-52,54-65535 > dalan-quic-refused", "in-443 > tunnel-dns-de", usualRule,
		}},
		{"while the usual tunnel is up", func(d *model.ServerTunnel) { d.DNS = &model.DNSSettings{When: model.DNSWhenDown} }, []string{usualRule}},
		{"while it is down", func(d *model.ServerTunnel) {
			d.DNS, d.Carrying = &model.DNSSettings{When: model.DNSWhenDown}, []string{"in-443"}
		}, []string{"in-443 udp:1-52,54-65535 > dalan-quic-refused", "in-443 > tunnel-dns-de", usualRule}},
		{"with the SOCKS door only", func(d *model.ServerTunnel) {
			d.RouteInbounds, d.DNS = nil, &model.DNSSettings{Socks: true, SocksPort: 10853}
		}, []string{"tunnel-dns-de-socks > tunnel-dns-de", usualRule}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := dns
			tc.set(&d)
			if got, _ := ruleLines(t, usual, d); strings.Join(got, "\n") != strings.Join(tc.want, "\n") {
				t.Fatalf("rules:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tc.want, "\n"))
			}
		})
	}
}

func TestDNSExitRefusesUDPButDNS(t *testing.T) {
	got, _ := ruleLines(t, dnsEnd(model.TunnelRoleBridge))
	want := "tunnel-dns-de-relay,tunnel-dns-de-relay-socks udp:1-52,54-65535 > dalan-quic-refused"
	if len(got) != 3 || got[1] != want {
		t.Fatalf("rules = %q, want the second to be %q", got, want)
	}
}
