package tunnelroute

import (
	"encoding/json"
	"slices"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// notDNS are the UDP ports a DNS tunnel refuses: a call or a game would only fill it, and browsers and apps go
// over to TCP at once when QUIC is refused.
const notDNS = "1-52,54-65535"

func dnsSocksTag(name string) string { return PortalOutboundTag(name) + "-socks" }

// DNSSocksAccount is the account of the SOCKS door of a DNS tunnel. It differs from that of the relay, because
// people type it into other programs.
func DNSSocksAccount(t model.ServerTunnel) (user, pass string) {
	t.UUID += "-door"
	user, pass = backpack.RelayCredentials(t)
	return user, pass[:20]
}

// dnsFirst puts DNS tunnels before the others, so that an inbound they carry does not take its usual way.
func dnsFirst(tunnels []model.ServerTunnel) []model.ServerTunnel {
	out := slices.Clone(tunnels)
	slices.SortStableFunc(out, func(a, b model.ServerTunnel) int {
		rank := func(t model.ServerTunnel) int {
			if t.Engine == model.TunnelEngineDNS && t.Role == model.TunnelRolePortal {
				return 0
			}
			return 1
		}
		return rank(a) - rank(b)
	})
	return out
}

// dnsEntry gives the SOCKS door of an entry end and the rules of what leaves through it.
func dnsEntry(t model.ServerTunnel) (in []xray.InboundConfig, rules []any) {
	own := t.DNSOrDefault()
	from := t.RouteInbounds
	if own.When == model.DNSWhenDown {
		from = t.Carrying
	}
	if len(from) > 0 {
		rules = append(rules, map[string]any{
			"type": "field", "inboundTag": from, "network": "udp", "port": notDNS, "outboundTag": quicRefusedTag,
		}, map[string]any{
			"type": "field", "inboundTag": from, "outboundTag": PortalOutboundTag(t.Name),
		})
	}
	if own.Socks {
		user, pass := DNSSocksAccount(t)
		settings, _ := json.Marshal(map[string]any{
			"auth": "password", "udp": false, "accounts": []any{map[string]any{"user": user, "pass": pass}},
		})
		in = append(in, xray.InboundConfig{
			Listen: json_util.RawMessage(`"127.0.0.1"`), Port: own.SocksPort, Protocol: "socks",
			Settings: settings, Tag: dnsSocksTag(t.Name),
		})
		rules = append(rules, map[string]any{
			"type": "field", "inboundTag": []string{dnsSocksTag(t.Name)}, "outboundTag": PortalOutboundTag(t.Name),
		})
	}
	return in, rules
}
