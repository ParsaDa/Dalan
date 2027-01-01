// Package tunnelroute wires the tunnels of every engine into the generated Xray config.
package tunnelroute

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/carrier"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const defaultExitOutbound = "direct"

// speedtestOutboundTag carries the link speed test to the exit's loopback responder; "direct" blocks
// private addresses, so the test was accepted and never answered.
const speedtestOutboundTag = "tunnel-speedtest"

// quicRefusedTag swallows QUIC from tunnels: inside a tunnel it is slower than the TCP browsers fall back to.
const quicRefusedTag = "dalan-quic-refused"

// PortalOutboundTag is the routable outbound a portal tunnel appears as; balancers and rules may target it.
func PortalOutboundTag(name string) string { return "tunnel-" + name }

func relayInboundTag(name string) string { return "tunnel-" + name + "-relay" }

func relaySocksTag(name string) string { return relayInboundTag(name) + "-socks" }

// relaySocksHost has the SOCKS door on the relay's own port, so a second port need not be found and kept free.
const relaySocksHost = "127.0.0.2"

// Apply adds the relay of every enabled tunnel to a generated config; the stored template is never touched.
func Apply(cfg *xray.Config, tunnels []model.ServerTunnel) error {
	var outbounds []any
	if len(cfg.OutboundConfigs) > 0 {
		if err := json.Unmarshal(cfg.OutboundConfigs, &outbounds); err != nil {
			return fmt.Errorf("tunnels: outbounds section is unparsable: %w", err)
		}
	}
	routing := map[string]any{}
	if len(cfg.RouterConfig) > 0 {
		if err := json.Unmarshal(cfg.RouterConfig, &routing); err != nil {
			return fmt.Errorf("tunnels: routing section is unparsable: %w", err)
		}
	}
	existing, _ := routing["rules"].([]any)
	var rules []any
	changed, exitOuts, refused := false, false, false
	refuse := func() {
		if !refused {
			outbounds = append(outbounds, map[string]any{"tag": quicRefusedTag, "protocol": "blackhole"})
			refused = true
		}
	}

	for _, t := range dnsFirst(tunnels) {
		if !t.Enable || t.ParentId > 0 || t.RelayPort == 0 || !hasRelay(t.Engine) {
			continue
		}
		changed = true
		switch t.Role {
		case model.TunnelRolePortal:
			outbounds = append(outbounds, relayOutbound(t))
			if t.Engine == model.TunnelEngineDNS {
				in, own := dnsEntry(t)
				if len(own) > 0 {
					refuse()
				}
				cfg.InboundConfigs, rules = append(cfg.InboundConfigs, in...), append(rules, own...)
				continue
			}
			if len(t.RouteInbounds) > 0 {
				rules = append(rules, map[string]any{
					"type": "field", "inboundTag": t.RouteInbounds, "outboundTag": PortalOutboundTag(t.Name),
				})
			}
		case model.TunnelRoleBridge:
			cfg.InboundConfigs = append(cfg.InboundConfigs, relayInbound(t), relaySocksInbound(t))
			if !exitOuts {
				outbounds = append(outbounds,
					// Without a rule of its own, freedom refuses loopback to whoever came in over VLESS.
					map[string]any{"tag": speedtestOutboundTag, "protocol": "freedom", "settings": map[string]any{
						"finalRules": []any{map[string]any{"action": "allow", "ip": []string{"127.0.0.1"}}},
					}})
				refuse()
				exitOuts = true
			}
			udp := "443"
			if t.Engine == model.TunnelEngineDNS {
				udp = notDNS
			}
			relay := []string{relayInboundTag(t.Name), relaySocksTag(t.Name)}
			rules = append(rules, map[string]any{
				"type": "field", "inboundTag": relay,
				"ip": []string{"127.0.0.1"}, "port": strconv.Itoa(backpack.ThroughputPort(t.RelayPort)),
				"outboundTag": speedtestOutboundTag,
			}, map[string]any{
				"type": "field", "inboundTag": relay, "network": "udp", "port": udp, "outboundTag": quicRefusedTag,
			})
			exit := t.ExitOutbound
			if exit == "" {
				exit = defaultExitOutbound
			}
			rules = append(rules, map[string]any{
				"type": "field", "inboundTag": relay, "outboundTag": exit,
			})
		default:
			return fmt.Errorf("tunnel %q: unknown role %q", t.Name, t.Role)
		}
	}
	// Re-marshalling reorders keys, so an untouched config must stay byte-identical for hot-apply diffs.
	if !changed {
		return nil
	}
	if hasEntry(tunnels) {
		if err := EnableOutboundStats(cfg); err != nil {
			return err
		}
	}

	// Tunnel rules go first so an operator's catch-all rule cannot swallow tunnel traffic.
	routing["rules"] = append(rules, existing...)
	newRouting, err := json.Marshal(routing)
	if err != nil {
		return err
	}
	newOutbounds, err := json.Marshal(outbounds)
	if err != nil {
		return err
	}
	cfg.RouterConfig = json_util.RawMessage(newRouting)
	cfg.OutboundConfigs = json_util.RawMessage(newOutbounds)
	return nil
}

// RelayEndpoints says where the entry end dials the relay of a tunnel, and which address beside loopback the
// exit end has to answer it at ("" for none).
func RelayEndpoints(t model.ServerTunnel) (dial, door string) {
	if t.Engine == model.TunnelEngineBackpack {
		return backpack.RelayEndpoints(t)
	}
	return forwarder.RelayEndpoints(t)
}

// RelayDial opens connections through an entry tunnel, so they leave at the exit server.
func RelayDial(t model.ServerTunnel) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dial, _ := RelayEndpoints(t)
	return backpack.RelayDial(t, dial)
}

// Doors are the addresses this server's exit tunnels have to answer the relay at, with the loopback address each
// leads to: Xray listens on loopback only, because the interface may not exist yet when it starts.
func Doors(tunnels []model.ServerTunnel) []carrier.Relay {
	var doors []carrier.Relay
	for _, t := range tunnels {
		if !t.Enable || t.Role != model.TunnelRoleBridge || t.ParentId > 0 || t.RelayPort == 0 {
			continue
		}
		if _, door := RelayEndpoints(t); door != "" {
			doors = append(doors, carrier.Relay{Listen: door, Dial: net.JoinHostPort("127.0.0.1", strconv.Itoa(t.RelayPort))})
		}
	}
	return doors
}

// The relay is a plain hop: the engine or its interface carries it to the exit. SOCKS is for an exit that runs a
// Dalan older than 0.8.2, which knows nothing else and turns UDP away.
func relayOutbound(t model.ServerTunnel) map[string]any {
	out := map[string]any{"tag": PortalOutboundTag(t.Name)}
	if t.StandIn != nil {
		t = *t.StandIn
	}
	dial, _ := RelayEndpoints(t)
	host, _, _ := net.SplitHostPort(dial)
	if t.RelayUDP {
		out["protocol"] = "vless"
		out["settings"] = map[string]any{
			"address": host, "port": t.RelayPort, "id": backpack.RelayUser(t).String(), "encryption": "none",
		}
		return out
	}
	user, pass := backpack.RelayCredentials(t)
	out["protocol"] = "socks"
	out["settings"] = map[string]any{"address": host, "port": t.RelayPort, "user": user, "pass": pass}
	return out
}

// relayInbound takes VLESS and hands anything else, the SOCKS of older entry ends and of the tests, to the door behind it.
func relayInbound(t model.ServerTunnel) xray.InboundConfig {
	settings, _ := json.Marshal(map[string]any{
		"decryption": "none",
		"clients":    []any{map[string]any{"id": backpack.RelayUser(t).String()}},
		"fallbacks":  []any{map[string]any{"dest": net.JoinHostPort(relaySocksHost, strconv.Itoa(t.RelayPort))}},
	})
	in := xray.InboundConfig{
		Listen: json_util.RawMessage(`"127.0.0.1"`), Port: t.RelayPort, Protocol: "vless",
		Settings: settings, Tag: relayInboundTag(t.Name),
	}
	if forwarder.SendsRealClientIP(t) {
		in.StreamSettings = json_util.RawMessage(`{"network":"raw","sockopt":{"acceptProxyProtocol":true}}`)
	}
	return in
}

func relaySocksInbound(t model.ServerTunnel) xray.InboundConfig {
	user, pass := backpack.RelayCredentials(t)
	settings, _ := json.Marshal(map[string]any{
		"auth": "password", "udp": false,
		"accounts": []any{map[string]any{"user": user, "pass": pass}},
	})
	return xray.InboundConfig{
		Listen: json_util.RawMessage(`"` + relaySocksHost + `"`), Port: t.RelayPort, Protocol: "socks",
		Settings: settings, Tag: relaySocksTag(t.Name),
	}
}

// Routable reports whether an entry tunnel exists as an outbound in the generated config: every engine
// reaches Xray through its relay port, so a tunnel without one is none.
func Routable(t model.ServerTunnel) bool {
	if !t.Enable || t.Role != model.TunnelRolePortal || t.ManagePort > 0 {
		return false
	}
	return t.RelayPort > 0
}

// hasRelay leaves out the rows of an engine this version no longer has.
func hasRelay(engine string) bool {
	return model.ExternalEngine(engine) || engine == model.TunnelEngineCTunnel || engine == model.TunnelEngineDalan ||
		engine == model.TunnelEngineDNS
}

func hasEntry(tunnels []model.ServerTunnel) bool {
	for _, t := range tunnels {
		if Routable(t) {
			return true
		}
	}
	return false
}

// EnableOutboundStats turns on the counters behind a tunnel's traffic totals; the stored template is untouched.
func EnableOutboundStats(cfg *xray.Config) error {
	policy := map[string]any{}
	if len(cfg.Policy) > 0 {
		if err := json.Unmarshal(cfg.Policy, &policy); err != nil {
			return fmt.Errorf("tunnels: policy section is unparsable: %w", err)
		}
	}
	system, _ := policy["system"].(map[string]any)
	if system == nil {
		system = map[string]any{}
	}
	if system["statsOutboundUplink"] == true && system["statsOutboundDownlink"] == true {
		return nil
	}
	system["statsOutboundUplink"], system["statsOutboundDownlink"] = true, true
	policy["system"] = system
	raw, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	cfg.Policy = json_util.RawMessage(raw)
	return nil
}
