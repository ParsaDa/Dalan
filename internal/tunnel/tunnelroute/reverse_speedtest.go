package tunnelroute

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// ReverseSpeedtestPort is where the bridge of a reverse tunnel answers the speed test. Both servers must
// agree on it, since nothing else is exchanged between them.
const ReverseSpeedtestPort = 65400

const (
	reverseSpeedtestInbound  = "reverse-speedtest"
	reverseSpeedtestOutbound = "reverse-speedtest-answer"
	// speedtestUserLevel has no policy, so the test's own sign-in never shows up as an online client.
	speedtestUserLevel = 9999
)

// ReverseSpeedtestAddr is the responder as the bridge's own server sees it.
func ReverseSpeedtestAddr() string {
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(ReverseSpeedtestPort))
}

type socksAccount struct {
	User string `json:"user"`
	Pass string `json:"pass"`
}

// ApplyReverseSpeedtest lets the panel reach the bridge of every reverse tunnel in cfg: a portal gets a
// loopback door with one account per reverse tag, a bridge gets a way to this server's responder.
func ApplyReverseSpeedtest(cfg *xray.Config) error {
	accounts := portalAccounts(cfg)
	bridges := bridgeTags(cfg.OutboundConfigs)
	if len(accounts) == 0 && len(bridges) == 0 {
		return nil
	}
	routing := map[string]any{}
	if len(cfg.RouterConfig) > 0 {
		if err := json.Unmarshal(cfg.RouterConfig, &routing); err != nil {
			return fmt.Errorf("reverse speed test: routing section is unparsable: %w", err)
		}
	}
	var rules []any
	if len(accounts) > 0 {
		in, err := reverseDoor(cfg, accounts)
		if err != nil {
			return err
		}
		cfg.InboundConfigs = append(cfg.InboundConfigs, in)
		for _, a := range accounts {
			rules = append(rules, map[string]any{
				"type": "field", "inboundTag": []string{reverseSpeedtestInbound}, "user": []string{a.User}, "outboundTag": a.User,
			})
		}
	}
	if len(bridges) > 0 {
		var outbounds []any
		if err := json.Unmarshal(cfg.OutboundConfigs, &outbounds); err != nil {
			return fmt.Errorf("reverse speed test: outbounds section is unparsable: %w", err)
		}
		port := strconv.Itoa(ReverseSpeedtestPort)
		// Xray refuses everything a reverse tunnel brings unless a rule of the outbound allows it.
		outbounds = append(outbounds, map[string]any{
			"tag": reverseSpeedtestOutbound, "protocol": "freedom",
			"settings": map[string]any{"finalRules": []any{map[string]any{
				"action": "allow", "network": "tcp", "ip": []string{"127.0.0.1"}, "port": port,
			}}},
		})
		raw, err := json.Marshal(outbounds)
		if err != nil {
			return err
		}
		cfg.OutboundConfigs = json_util.RawMessage(raw)
		rules = append(rules, map[string]any{
			"type": "field", "inboundTag": bridges, "ip": []string{"127.0.0.1"}, "port": port,
			"outboundTag": reverseSpeedtestOutbound,
		})
	}
	existing, _ := routing["rules"].([]any)
	routing["rules"] = append(rules, existing...)
	raw, err := json.Marshal(routing)
	if err != nil {
		return err
	}
	cfg.RouterConfig = json_util.RawMessage(raw)
	return nil
}

// HasReverseBridge reports whether this server is the far end of a reverse tunnel, so it has to answer speed tests.
func HasReverseBridge(cfg *xray.Config) bool {
	return cfg != nil && len(bridgeTags(cfg.OutboundConfigs)) > 0
}

// ReverseSpeedtestDial opens connections that leave at the bridge of the reverse tunnel tag; cfg is the
// config the core runs, since only that one knows the door.
func ReverseSpeedtestDial(cfg *xray.Config, tag string) (func(ctx context.Context, network, addr string) (net.Conn, error), error) {
	addr, account, err := reverseAccount(cfg, tag)
	if err != nil {
		return nil, err
	}
	return backpack.SocksDial(addr, account.User, account.Pass), nil
}

// ReverseProxyURL is the same door as a proxy address: what goes through it leaves at the bridge of tag.
func ReverseProxyURL(cfg *xray.Config, tag string) (string, error) {
	addr, account, err := reverseAccount(cfg, tag)
	if err != nil {
		return "", err
	}
	return (&url.URL{Scheme: "socks5", Host: addr, User: url.UserPassword(account.User, account.Pass)}).String(), nil
}

// ReverseTags are the outbounds the reverse tunnels of cfg add while their bridge is connected. A rule may
// name one at any time: until it connects, the core closes the connection instead of sending it elsewhere.
func ReverseTags(cfg *xray.Config) []string {
	var tags []string
	for _, a := range portalAccounts(cfg) {
		tags = append(tags, a.User)
	}
	return tags
}

func reverseAccount(cfg *xray.Config, tag string) (string, socksAccount, error) {
	for _, in := range cfg.InboundConfigs {
		if in.Tag != reverseSpeedtestInbound {
			continue
		}
		var settings struct {
			Accounts []socksAccount `json:"accounts"`
		}
		if err := json.Unmarshal(in.Settings, &settings); err != nil {
			return "", socksAccount{}, err
		}
		for _, a := range settings.Accounts {
			if a.User == tag {
				return net.JoinHostPort("127.0.0.1", strconv.Itoa(in.Port)), a, nil
			}
		}
	}
	return "", socksAccount{}, fmt.Errorf("the running Xray has no reverse tunnel %q on this server; it may be disabled or not applied yet", tag)
}

func reverseDoor(cfg *xray.Config, accounts []socksAccount) (xray.InboundConfig, error) {
	used := make(map[int]bool, len(cfg.InboundConfigs))
	for _, in := range cfg.InboundConfigs {
		used[in.Port] = true
	}
	port := ReverseSpeedtestPort + 1
	for used[port] {
		port++
	}
	settings, err := json.Marshal(map[string]any{
		"auth": "password", "udp": false, "accounts": accounts, "userLevel": speedtestUserLevel,
	})
	return xray.InboundConfig{
		Listen: json_util.RawMessage(`"127.0.0.1"`), Port: port, Protocol: "socks",
		Settings: settings, Tag: reverseSpeedtestInbound,
	}, err
}

type reverseTag struct {
	Reverse struct {
		Tag string `json:"tag"`
	} `json:"reverse"`
}

func (r reverseTag) tag() string { return strings.TrimSpace(r.Reverse.Tag) }

// portalAccounts derives the password from the client's own secret, so the config does not change on every build.
func portalAccounts(cfg *xray.Config) []socksAccount {
	var accounts []socksAccount
	seen := map[string]bool{}
	for _, in := range cfg.InboundConfigs {
		if in.Protocol != "vless" || !bytes.Contains(in.Settings, []byte(`"reverse"`)) {
			continue
		}
		var settings struct {
			Clients []struct {
				reverseTag
				ID string `json:"id"`
			} `json:"clients"`
		}
		if json.Unmarshal(in.Settings, &settings) != nil {
			continue
		}
		for _, c := range settings.Clients {
			tag := c.tag()
			if tag == "" || seen[tag] {
				continue
			}
			seen[tag] = true
			mac := hmac.New(sha256.New, []byte(c.ID))
			mac.Write([]byte("dalan-reverse-speedtest:" + tag))
			accounts = append(accounts, socksAccount{User: tag, Pass: hex.EncodeToString(mac.Sum(nil))[:32]})
		}
	}
	return accounts
}

// bridgeTags are the inbound tags traffic of a reverse tunnel arrives with on the bridge's own server.
func bridgeTags(raw json_util.RawMessage) []string {
	type server struct {
		reverseTag
		Users []reverseTag `json:"users"`
	}
	var outbounds []struct {
		Protocol string `json:"protocol"`
		Settings struct {
			server
			Vnext []server `json:"vnext"`
		} `json:"settings"`
	}
	if json.Unmarshal(raw, &outbounds) != nil {
		return nil
	}
	var tags []string
	for _, o := range outbounds {
		if o.Protocol != "vless" {
			continue
		}
		tag := o.Settings.tag()
		for _, v := range o.Settings.Vnext {
			for _, u := range v.Users {
				tag = cmp.Or(tag, u.tag())
			}
		}
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}
