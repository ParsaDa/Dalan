package service

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/dnspick"
)

// The DNS is applied after tunnels and other generated parts, so it has to see the relay rule of an exit tunnel.
func TestTheGeneratedConfigUsesTheChosenDNS(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	var svc XrayService
	before, err := svc.GetXrayConfig()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(before.OutboundConfigs), "dalan-dns") || len(before.DNSConfig) > 0 {
		t.Fatalf("a DNS is set before anybody chose one: %s", before.DNSConfig)
	}
	raw, _ := json.Marshal(dnspick.Choice{Main: "adguard", Backup: "controld-ads", Answer: true})
	if err := (&SettingService{}).saveSetting(serverDNSKey, string(raw)); err != nil {
		t.Fatal(err)
	}
	cfg, err := svc.GetXrayConfig()
	if err != nil {
		t.Fatal(err)
	}
	var dns struct {
		Servers []struct{ Address string } `json:"servers"`
	}
	if err := json.Unmarshal(cfg.DNSConfig, &dns); err != nil || len(dns.Servers) != 3 || dns.Servers[0].Address != "udp+local://94.140.14.14:53" || dns.Servers[1].Address != "udp+local://76.76.2.2:53" {
		t.Fatalf("dns = %s (%v)", cfg.DNSConfig, err)
	}
	if !strings.Contains(string(cfg.RouterConfig), "dalan-dns") {
		t.Errorf("users' DNS is not answered: %s", cfg.RouterConfig)
	}
}
