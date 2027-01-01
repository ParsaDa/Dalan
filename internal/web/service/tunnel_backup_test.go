package service

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// threeNodes makes the entry ends of ir1, ir2 and ir3 on one port and returns a function that says who is up.
func threeNodes(t *testing.T) (svc *TunnelService, ids []int, up func(names ...string)) {
	t.Helper()
	svc = newTunnelDB(t)
	dir := fakeForwarder(t, model.TunnelEngineDalan, true)
	names := []string{"ir1", "ir2", "ir3"}
	for _, name := range names {
		portal, err := svc.CreatePortal(dalanSpec(name, 2083), nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, portal.Id)
	}
	standIns.reset()
	t.Cleanup(standIns.reset)
	return svc, ids, func(upNames ...string) {
		for _, name := range names {
			st := dalan.DalanStatus{At: time.Now().Unix()}
			if slices.Contains(upNames, name) {
				st.Sending, st.Receiving = "https", "https"
			}
			b, _ := json.Marshal(st)
			if err := os.WriteFile(forwarder.DalanStatusFile(dir, name), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func setBackups(t *testing.T, svc *TunnelService, id int, backups ...int) error {
	t.Helper()
	tun, err := svc.get(id)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Update(id, TunnelEdit{Address: tun.Address, Port: tun.Port, Transport: tun.Transport, Options: tun.Options, Backups: backups})
	return err
}

// relayPortOf reads which relay the outbound of a tunnel leads to in the generated config.
func relayPortOf(t *testing.T, tag string) int {
	t.Helper()
	cfg := &xray.Config{}
	if err := injectTunnels(database.GetDB(), cfg); err != nil {
		t.Fatal(err)
	}
	var outs []struct {
		Tag      string `json:"tag"`
		Settings struct {
			Port int `json:"port"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(cfg.OutboundConfigs, &outs); err != nil {
		t.Fatal(err)
	}
	for _, o := range outs {
		if o.Tag == tag {
			return o.Settings.Port
		}
	}
	t.Fatalf("no outbound %q", tag)
	return 0
}

func TestUsersOfADownNodeAreRoutedOverItsBackupsInOrderAndComeBack(t *testing.T) {
	svc, ids, up := threeNodes(t)
	if err := setBackups(t, svc, ids[0], ids[1], ids[2]); err != nil {
		t.Fatal(err)
	}
	port := map[string]int{}
	for i, id := range ids {
		tun, err := svc.get(id)
		if err != nil {
			t.Fatal(err)
		}
		port[[]string{"ir1", "ir2", "ir3"}[i]] = tun.RelayPort
	}
	now := time.Now()
	leadsTo := func(want, when string) {
		t.Helper()
		if got := relayPortOf(t, "tunnel-ir1"); got != port[want] {
			t.Fatalf("%s: tunnel-ir1 leads to port %d, want the relay of %s (%v)", when, got, want, port)
		}
	}
	follow := func(after time.Duration, names ...string) {
		t.Helper()
		now = now.Add(after)
		up(names...)
		if err := svc.followBackups(now); err != nil {
			t.Fatal(err)
		}
	}
	follow(0, "ir1", "ir2", "ir3")
	leadsTo("ir1", "all up")
	follow(5*time.Second, "ir2", "ir3")
	leadsTo("ir1", "just gone")
	follow(standInAfter, "ir2", "ir3")
	leadsTo("ir2", "gone for a while")
	follow(5*time.Second, "ir3")
	follow(standInAfter, "ir3")
	leadsTo("ir3", "the first backup went too")
	follow(5*time.Second, "ir1", "ir2", "ir3")
	leadsTo("ir3", "just back")
	follow(standBackAfter, "ir1", "ir2", "ir3")
	leadsTo("ir1", "back for a while")
	if got := relayPortOf(t, "tunnel-ir2"); got != port["ir2"] {
		t.Fatalf("a tunnel without backups moved to port %d", got)
	}
}

func TestBackupsHaveToBeOtherDalanTunnelsOfThisServer(t *testing.T) {
	svc, ids, _ := threeNodes(t)
	fakeForwarder(t, model.TunnelEngineCarrier, true)
	carrierCanRun(t)
	other, err := svc.CreatePortal(carrierPortalSpec("gre1"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, backups := range map[string][]int{"itself": {ids[0]}, "twice": {ids[1], ids[1]}, "does not exist": {9999}, "Dalan Tunnel": {other.Id}} {
		if err := setBackups(t, svc, ids[0], backups...); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("backups %v: %v, want an error about %q", backups, err, name)
		}
	}
}

func TestDeletingATunnelTakesItOutOfTheBackupsOfOthers(t *testing.T) {
	svc, ids, _ := threeNodes(t)
	if err := setBackups(t, svc, ids[0], ids[1], ids[2]); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ids[1]); err != nil {
		t.Fatal(err)
	}
	tun, err := svc.get(ids[0])
	if err != nil || !reflect.DeepEqual(tun.Backups, []int{ids[2]}) {
		t.Fatalf("backups %v, %v; want only the tunnel that is left", tun.Backups, err)
	}
}

func TestDalanTunnelsShareTheirPortsAndNobodyElseGetsThem(t *testing.T) {
	svc := newTunnelDB(t)
	fakeForwarder(t, model.TunnelEngineDalan, true)
	fakeForwarder(t, model.TunnelEngineCarrier, true)
	spec := dalanSpec("ir1", 2083)
	spec.Options = map[string]any{"backupPort": "2087"}
	first, err := svc.CreatePortal(spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.CreatePortal(dalanSpec("ir2", 2083), nil)
	if err != nil {
		t.Fatalf("a second node on the shared port: %v", err)
	}
	if a, b := first.Options["udpPorts"], second.Options["udpPorts"]; a == nil || a != b {
		t.Fatalf("UDP ports %v and %v, want one range for the shared port", a, b)
	}
	choices, err := svc.DalanPorts("", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if c := choiceOf(t, choices.HTTPS, "2083"); !c.Free || !reflect.DeepEqual(c.SharedWith, []string{"ir1", "ir2"}) {
		t.Errorf("the shared port: %+v", c)
	}
	if c := choiceOf(t, choices.HTTPS, "2087"); !c.Free || !reflect.DeepEqual(c.SharedWith, []string{"ir1"}) {
		t.Errorf("the backup port: %+v", c)
	}
	for _, port := range []int{2083, 2087} {
		if owner := PortOwner(port); owner != `the tunnel "ir1"` {
			t.Errorf("port %d belongs to %q for everybody else", port, owner)
		}
		other := tunnel.PortalSpec{Name: "bp1", Address: "203.0.113.10", Port: port, Transport: "tcpmux", ForwardPorts: []string{"2222=22"}}
		if _, err := svc.CreatePortal(other, nil); err == nil || !strings.Contains(err.Error(), "already used") {
			t.Errorf("a BackPack tunnel on port %d: %v", port, err)
		}
	}
}

func TestTheExitKeepsThePortItIsDialledOn(t *testing.T) {
	svc := newTunnelDB(t)
	fakeForwarder(t, model.TunnelEngineDalan, true)
	spec := dalanSpec("ir1", 8443)
	spec.Options = map[string]any{"bothWays": "on", "backPort": "2083"}
	portal, err := tunnel.NewPortal(spec)
	if err != nil {
		t.Fatal(err)
	}
	link, err := tunnel.SetupLink(portal)
	if err != nil {
		t.Fatal(err)
	}
	in := &model.Inbound{Port: 2083, Remark: "main", Tag: "in-2083", Protocol: model.VLESS}
	if err := database.GetDB().Create(in).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Import(link, "direct"); err == nil || !strings.Contains(err.Error(), `port 2083 is already used on this server by the inbound "main"`) {
		t.Fatalf("the exit was made on the port of an inbound: %v", err)
	}
	if err := database.GetDB().Delete(in).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Import(link, "direct"); err != nil {
		t.Fatal(err)
	}
	if owner := PortOwner(2083); owner != `the tunnel "ir1"` {
		t.Errorf("port 2083 belongs to %q, want the tunnel that listens there", owner)
	}
}
