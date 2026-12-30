package dnspick

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const (
	answerTag = "dalan-dns"
	// serverTimeoutMs is short, because the next resolver is asked only after it.
	serverTimeoutMs = 2000
)

// Apply makes the chosen resolvers answer for whatever leaves through this server. The stored template is
// never touched, and hosts and resolvers for single domains that the admin set by hand stay in front.
func Apply(cfg *xray.Config, c Choice) error {
	if c.Main == "" {
		return nil
	}
	if err := c.Validate(); err != nil {
		return err
	}
	main, err := Find(c.Main)
	if err != nil {
		return err
	}
	dns := map[string]any{}
	if err := decode(cfg.DNSConfig, &dns, "dns"); err != nil {
		return err
	}
	var outbounds []any
	if err := decode(cfg.OutboundConfigs, &outbounds, "outbounds"); err != nil {
		return err
	}
	routing := map[string]any{}
	if err := decode(cfg.RouterConfig, &routing, "routing"); err != nil {
		return err
	}

	servers := []any{}
	existing, _ := dns["servers"].([]any)
	for _, s := range existing {
		if entry, ok := s.(map[string]any); ok {
			if domains, _ := entry["domains"].([]any); len(domains) > 0 {
				servers = append(servers, s)
			}
		}
	}
	for _, address := range c.servers(main) {
		servers = append(servers, map[string]any{"address": address, "timeoutMs": serverTimeoutMs})
	}
	dns["servers"] = servers

	exits := map[string]bool{}
	firstIsExit := false
	for i, o := range outbounds {
		out, _ := o.(map[string]any)
		if out == nil || out["protocol"] != "freedom" || !askChosen(out) {
			continue
		}
		tag, _ := out["tag"].(string)
		exits[tag] = true
		firstIsExit = firstIsExit || i == 0
	}
	if c.Answer {
		outbounds = append(outbounds, answerOutbound(main))
		rules, _ := routing["rules"].([]any)
		routing["rules"] = answerRules(rules, exits, firstIsExit)
	}

	if cfg.DNSConfig, err = encode(dns); err != nil {
		return err
	}
	if cfg.OutboundConfigs, err = encode(outbounds); err != nil {
		return err
	}
	cfg.RouterConfig, err = encode(routing)
	return err
}

// servers lists what Xray asks in turn. "+local" dials from this server itself, past every routing rule.
func (c Choice) servers(main Provider) []string {
	resolvers := []Provider{main}
	if backup, err := Find(c.Backup); c.Backup != "" && err == nil {
		resolvers = append(resolvers, backup)
	}
	var first, second []string
	for _, p := range resolvers {
		if p.overHTTPS(c.Doh) {
			first = append(first, "https+local://"+strings.TrimPrefix(p.Doh, "https://"))
			continue
		}
		first = append(first, "udp+local://"+hostPort(p.Plain[0]))
		if len(p.Plain) > 1 && len(second) == 0 {
			second = append(second, "udp+local://"+hostPort(p.Plain[1]))
		}
	}
	return append(first, second...)
}

// askChosen makes an exit resolve names with Xray's DNS and refuse the zero address, which is how many
// resolvers say "blocked". It reports false for an outbound that hands its traffic on to another.
func askChosen(out map[string]any) bool {
	stream, _ := out["streamSettings"].(map[string]any)
	if stream == nil {
		stream = map[string]any{}
	}
	sockopt, _ := stream["sockopt"].(map[string]any)
	if sockopt == nil {
		sockopt = map[string]any{}
	}
	if through, _ := sockopt["dialerProxy"].(string); through != "" {
		return false
	}
	settings, _ := out["settings"].(map[string]any)
	if settings == nil {
		settings = map[string]any{}
	}
	sockopt["domainStrategy"] = forced(out["targetStrategy"], settings["targetStrategy"], settings["domainStrategy"], sockopt["domainStrategy"])
	delete(out, "targetStrategy")
	delete(settings, "targetStrategy")
	delete(settings, "domainStrategy")
	stream["sockopt"] = sockopt
	out["streamSettings"] = stream

	key := "finalRules"
	if _, ok := settings["firewall"].([]any); ok {
		key = "firewall"
	}
	rules, _ := settings[key].([]any)
	settings[key] = append([]any{map[string]any{
		"action": "block", "ip": []string{"0.0.0.0/32", "::/128"}, "delay": "0",
	}}, rules...)
	out["settings"] = settings
	return true
}

// forced keeps the address family an exit prefers. The "Use" strategies fall back to the server's own DNS
// when a name is blocked, which would open it.
func forced(strategies ...any) string {
	for _, s := range strategies {
		name, _ := s.(string)
		for _, prefix := range []string{"useip", "forceip"} {
			if rest, ok := strings.CutPrefix(strings.ToLower(name), prefix); ok && rest != "" {
				return "ForceIP" + rest
			}
		}
	}
	return "ForceIPv4v6"
}

// answerOutbound answers addresses from Xray's DNS. HTTPS records come back empty, since they can carry
// addresses past the filter, and everything else goes to the chosen resolver.
func answerOutbound(main Provider) map[string]any {
	settings := map[string]any{"rules": []any{
		map[string]any{"action": "hijack", "qType": "1,28"},
		map[string]any{"action": "return", "qType": "64,65"},
		map[string]any{"action": "direct"},
	}}
	if len(main.Plain) > 0 {
		host, port, ok := strings.Cut(hostPort(main.Plain[0]), ":")
		if ok && !strings.Contains(port, ":") {
			settings["rewriteAddress"], settings["rewritePort"] = host, json.Number(port)
		}
	}
	return map[string]any{"tag": answerTag, "protocol": "dns", "settings": settings}
}

// answerRules catches plain DNS only where it would have left through this server: DNS that a rule sends into
// a tunnel is answered at the other end.
func answerRules(rules []any, exits map[string]bool, firstIsExit bool) []any {
	out := make([]any, 0, len(rules)+1)
	for _, r := range rules {
		rule, _ := r.(map[string]any)
		tag, _ := rule["outboundTag"].(string)
		if _, hasPort := rule["port"]; rule != nil && exits[tag] && !hasPort && rule["enabled"] != false {
			caught := map[string]any{}
			for k, v := range rule {
				if k != "ruleTag" {
					caught[k] = v
				}
			}
			caught["port"], caught["outboundTag"] = "53", answerTag
			out = append(out, caught)
		}
		out = append(out, r)
	}
	if firstIsExit {
		out = append(out, map[string]any{"type": "field", "port": "53", "network": "tcp,udp", "outboundTag": answerTag})
	}
	return out
}

func decode(raw json_util.RawMessage, into any, section string) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("dns: %s section is unparsable: %w", section, err)
	}
	return nil
}

func encode(v any) (json_util.RawMessage, error) {
	raw, err := json.Marshal(v)
	return json_util.RawMessage(raw), err
}
