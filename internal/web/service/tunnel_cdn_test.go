package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
)

func cdnPortal(t *testing.T, svc *TunnelService, name string, port int, mode string) *model.ServerTunnel {
	t.Helper()
	spec := dalanSpec(name, port)
	spec.Mode, spec.Options = mode, map[string]any{"cdn": "cdn.example.com"}
	portal, err := svc.CreatePortal(spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	return portal
}

func addressesOf(t *testing.T, svc *TunnelService, id int) string {
	t.Helper()
	got, err := svc.get(id)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(cdnAddressesOf(*got), " ")
}

func TestAddressesFoundOnTheExitSurviveAnEditOfTheEntry(t *testing.T) {
	svc := newTunnelDB(t)
	fakeForwarder(t, model.TunnelEngineDalan, true)
	portal := cdnPortal(t, svc, "nl", 8443, model.TunnelModeReverse)
	if err := database.GetDB().Delete(&model.ServerTunnel{}, portal.Id).Error; err != nil { // the exit end has its own panel
		t.Fatal(err)
	}
	send := func(options map[string]any) int {
		t.Helper()
		portal.Options = options
		link, err := tunnel.SetupLink(*portal)
		if err != nil {
			t.Fatal(err)
		}
		exit, err := svc.Import(link, "")
		if err != nil {
			t.Fatal(err)
		}
		return exit.Id
	}
	id := send(map[string]any{"cdn": "cdn.example.com"})
	if err := svc.SetCDNAddresses(id, []string{"185.143.233.7", "94.101.182.3"}); err != nil {
		t.Fatal(err)
	}
	send(map[string]any{"cdn": "cdn.example.com", "connections": "4"})
	if got := addressesOf(t, svc, id); got != "185.143.233.7 94.101.182.3" {
		t.Fatalf("after an edit of the entry the exit tries %q", got)
	}
	send(map[string]any{"cdn": "cdn.example.com", "cdnAddresses": "185.215.232.9"})
	if got := addressesOf(t, svc, id); got != "185.215.232.9" {
		t.Fatalf("the addresses the entry names gave %q", got)
	}
	send(map[string]any{"cdn": "cdn.example.com"})
	if got := addressesOf(t, svc, id); got != "" {
		t.Fatalf("the entry took its own addresses back, and the exit still tries %q", got)
	}
}

func TestOnlyTheEndThatConnectsTakesAddresses(t *testing.T) {
	svc := newTunnelDB(t)
	fakeForwarder(t, model.TunnelEngineDalan, true)
	found := []string{"185.143.233.7"}
	waits := cdnPortal(t, svc, "waits", 8443, model.TunnelModeReverse)
	if err := svc.SetCDNAddresses(waits.Id, found); !errors.Is(err, errDialsElsewhere) {
		t.Errorf("a tunnel the other server connects gave %v", err)
	}
	checks := SiteCheckService{}
	if err := checks.StartCDNScan(CDNScanRequest{Provider: "arvan", Target: "tunnel:1"}); !errors.Is(err, errDialsElsewhere) {
		t.Errorf("a scan for it gave %v", err)
	}
	dials := cdnPortal(t, svc, "dials", 8444, model.TunnelModeDirect)
	for _, id := range []int{waits.Id, dials.Id} { // a node that cannot be reached
		if err := database.GetDB().Model(&model.ServerTunnel{}).Where("id = ?", id).Update("node_id", 99).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.SetCDNAddresses(dials.Id, found); err != nil || addressesOf(t, svc, dials.Id) != found[0] {
		t.Errorf("a tunnel this server connects needs no node, but gave %v", err)
	}
	if err := svc.SetCDNAddresses(waits.Id, found); err == nil || addressesOf(t, svc, waits.Id) != "" {
		t.Errorf("the node did not take the addresses, and that gave %v", err)
	}
	if err := svc.SetCDNAddresses(dials.Id, []string{"10.0.0.1"}); err == nil || !strings.Contains(err.Error(), "not a public") {
		t.Errorf("a private address gave %v", err)
	}
	if err := svc.SetCDNAddresses(dials.Id, nil); err != nil || addressesOf(t, svc, dials.Id) != "" {
		t.Errorf("clearing gave %v", err)
	}
}
