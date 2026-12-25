package tunnelroute

import (
	"context"
	"encoding/json"
	"net"
	"strconv"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func reverseConfig() *xray.Config {
	return &xray.Config{
		InboundConfigs: []xray.InboundConfig{
			{Protocol: "vless", Port: 443, Tag: "in-443", Settings: json_util.RawMessage(`{"clients":[
				{"id":"a","email":"user@x"},
				{"id":"b","email":"bridge@de","reverse":{"tag":"r-de"}},
				{"id":"c","email":"bridge@nl","reverse":{"tag":"r-nl"}}]}`)},
			{Protocol: "http", Port: ReverseSpeedtestPort + 1, Tag: "taken", Settings: json_util.RawMessage(`{}`)},
		},
		OutboundConfigs: json_util.RawMessage(`[{"tag":"direct","protocol":"freedom"},
			{"tag":"to-portal","protocol":"vless","settings":{"address":"203.0.113.1","port":443,"id":"b","reverse":{"tag":"from-ir"}}}]`),
		RouterConfig: json_util.RawMessage(`{"rules":[{"type":"field","network":"tcp,udp","outboundTag":"direct"}]}`),
	}
}

func rulesOf(t *testing.T, cfg *xray.Config) []map[string]any {
	t.Helper()
	var routing struct {
		Rules []map[string]any `json:"rules"`
	}
	if err := json.Unmarshal(cfg.RouterConfig, &routing); err != nil {
		t.Fatal(err)
	}
	return routing.Rules
}

func TestAPortalGetsOneDoorWhoseAccountsLeadToTheirReverseTag(t *testing.T) {
	cfg := reverseConfig()
	if err := ApplyReverseSpeedtest(cfg); err != nil {
		t.Fatal(err)
	}
	door := cfg.InboundConfigs[len(cfg.InboundConfigs)-1]
	if string(door.Listen) != `"127.0.0.1"` || door.Port != ReverseSpeedtestPort+2 {
		t.Fatalf("door listens on %s:%d, want loopback on the first free port %d", door.Listen, door.Port, ReverseSpeedtestPort+2)
	}
	routes := map[string]string{}
	for _, r := range rulesOf(t, cfg) {
		if in, ok := r["inboundTag"].([]any); ok && in[0] == door.Tag {
			routes[r["user"].([]any)[0].(string)] = r["outboundTag"].(string)
		}
	}
	if len(routes) != 2 || routes["r-de"] != "r-de" || routes["r-nl"] != "r-nl" {
		t.Fatalf("routes = %v, want each account to leave through its own reverse tag", routes)
	}
}

func TestABridgeAnswersTheSpeedTestBeforeAnyOtherRuleSeesIt(t *testing.T) {
	cfg := reverseConfig()
	if err := ApplyReverseSpeedtest(cfg); err != nil {
		t.Fatal(err)
	}
	rules := rulesOf(t, cfg)
	last := rules[len(rules)-1]
	if last["outboundTag"] != "direct" {
		t.Fatalf("the operator's catch-all must stay last, got %v", last)
	}
	var answer map[string]any
	for _, r := range rules {
		if in, ok := r["inboundTag"].([]any); ok && in[0] == "from-ir" {
			answer = r
		}
	}
	if answer["port"] != strconv.Itoa(ReverseSpeedtestPort) || answer["ip"].([]any)[0] != "127.0.0.1" {
		t.Fatalf("rule for the bridge = %v, want only the responder's address", answer)
	}
	var outbounds []struct {
		Tag      string `json:"tag"`
		Settings struct {
			FinalRules []map[string]any `json:"finalRules"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(cfg.OutboundConfigs, &outbounds); err != nil {
		t.Fatal(err)
	}
	for _, o := range outbounds {
		if o.Tag == answer["outboundTag"] {
			if len(o.Settings.FinalRules) != 1 || o.Settings.FinalRules[0]["port"] != strconv.Itoa(ReverseSpeedtestPort) {
				t.Fatalf("outbound rules = %v; without an allow rule Xray blocks everything a reverse tunnel brings", o.Settings)
			}
			return
		}
	}
	t.Fatalf("the rule names outbound %v, which does not exist", answer["outboundTag"])
}

func TestAConfigWithoutReverseTunnelsStaysByteForByte(t *testing.T) {
	cfg := reverseConfig()
	cfg.InboundConfigs = cfg.InboundConfigs[1:]
	cfg.OutboundConfigs = json_util.RawMessage(`[{"protocol":"freedom", "tag":"direct"}]`)
	routing := string(cfg.RouterConfig)
	if err := ApplyReverseSpeedtest(cfg); err != nil {
		t.Fatal(err)
	}
	if string(cfg.RouterConfig) != routing || string(cfg.OutboundConfigs) != `[{"protocol":"freedom", "tag":"direct"}]` || len(cfg.InboundConfigs) != 1 {
		t.Fatal("a config with no reverse tunnel was changed")
	}
}

func TestReverseDialUsesTheAccountOfTheTagInTheRunningConfig(t *testing.T) {
	cfg := reverseConfig()
	if err := ApplyReverseSpeedtest(cfg); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	asked := make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		b := make([]byte, 512)
		_, _ = c.Read(b)
		_, _ = c.Write([]byte{5, 2})
		_, _ = c.Read(b)
		asked <- string(b[2 : 2+int(b[1])])
	}()
	cfg.InboundConfigs[len(cfg.InboundConfigs)-1].Port = ln.Addr().(*net.TCPAddr).Port

	dial, err := ReverseSpeedtestDial(cfg, "r-nl")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = dial(context.Background(), "tcp", "127.0.0.1:1")
	if user := <-asked; user != "r-nl" {
		t.Fatalf("signed in as %q, want the account of the tag", user)
	}
	if _, err := ReverseSpeedtestDial(cfg, "gone"); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Fatalf("err = %v, want the unknown tag named", err)
	}
}
