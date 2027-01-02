package service

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

func dalanSpec(name string, port int) tunnel.PortalSpec {
	return tunnel.PortalSpec{Name: name, Address: "203.0.113.10", Port: port, Engine: model.TunnelEngineDalan, Transport: "auto"}
}

func rangesByTunnel(t *testing.T, svc *TunnelService) map[string]any {
	t.Helper()
	tunnels, err := svc.GetAll()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	for _, tun := range tunnels {
		out[tun.Name] = tun.Options["udpPorts"]
	}
	return out
}

func TestDalanTunnelTakesAFreeRangeOfUDPPortsAndKeepsIt(t *testing.T) {
	svc := newTunnelDB(t)
	fakeForwarder(t, model.TunnelEngineDalan, true)
	taken := map[string]bool{}
	ports := forwarder.DalanUDPRanges(0)
	for i, first := range []int{20480, 21504, 22528} { // three inbounds spoil three ranges
		in := model.Inbound{Port: first + 7, Tag: ports[i], Protocol: model.VLESS}
		if err := database.GetDB().Create(&in).Error; err != nil {
			t.Fatal(err)
		}
		taken[ports[i]] = true
	}
	for i := range 8 { // one range fewer than are left, for a program of this machine that holds one
		portal, err := svc.CreatePortal(dalanSpec("ir"+string(rune('a'+i)), 8440+i), nil)
		if err != nil {
			t.Fatalf("tunnel %d: %v", i+1, err)
		}
		got, _ := portal.Options["udpPorts"].(string)
		if got == "" || taken[got] {
			t.Fatalf("tunnel %d got the range %q, taken are %v", i+1, got, taken)
		}
		taken[got] = true
	}
	for i := range 2 {
		if _, err := svc.CreatePortal(dalanSpec("irx"+string(rune('a'+i)), 8450+i), nil); err != nil {
			t.Fatalf("with no unused range left a tunnel has to share one: %v", err)
		}
	}
	for name, used := range rangesByTunnel(t, svc) {
		if used == ports[0] || used == ports[1] || used == ports[2] {
			t.Errorf("%s got the range %s, where an inbound is", name, used)
		}
	}
	own := dalanSpec("irz", 8460)
	own.Options = map[string]any{"udpPorts": "20000-20600"}
	if _, err := svc.CreatePortal(own, nil); err == nil || !strings.Contains(err.Error(), "the inbound") {
		t.Fatalf("a range over an inbound: %v", err)
	}
}

func TestDalanTunnelNeedsATypedRangeWhenInboundsAreInAllOfThem(t *testing.T) {
	svc := newTunnelDB(t)
	fakeForwarder(t, model.TunnelEngineDalan, true)
	for _, ports := range forwarder.DalanUDPRanges(0) {
		first, _, _ := strings.Cut(ports, "-")
		port, _ := strconv.Atoi(first)
		if err := database.GetDB().Create(&model.Inbound{Port: port + 7, Tag: ports, Protocol: model.VLESS}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreatePortal(dalanSpec("irz", 8460), nil); err == nil || !strings.Contains(err.Error(), "type a free range") {
		t.Fatalf("a tunnel with no free range left: %v", err)
	}
}

func TestInboundCannotTakeAUDPPortOfADalanTunnel(t *testing.T) {
	svc := newTunnelDB(t)
	fakeForwarder(t, model.TunnelEngineDalan, true)
	portal, err := svc.CreatePortal(dalanSpec("ir1", 8443), nil)
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := forwarder.DalanUDPRange(*portal)
	udp := &model.Inbound{Port: first + 3, Protocol: model.Hysteria}
	if _, err := (&InboundService{}).checkPortConflict(udp, 0); err == nil || !strings.Contains(err.Error(), `the tunnel "ir1"`) {
		t.Fatalf("a UDP inbound inside the range: %v", err)
	}
	_, lastRaw, _ := forwarder.DalanRawRange(*portal)
	tcp := &model.Inbound{Port: lastRaw, Protocol: model.VLESS}
	if _, err := (&InboundService{}).checkPortConflict(tcp, 0); err == nil || !strings.Contains(err.Error(), "raw TCP ports") {
		t.Fatalf("a TCP inbound on a port of the raw packets: %v", err)
	}
	tcp.Port++
	if _, err := (&InboundService{}).checkPortConflict(tcp, 0); err != nil {
		t.Fatalf("a TCP inbound on a port that only UDP takes: %v", err)
	}
}

func TestDalanStatusShowsItsWays(t *testing.T) {
	svc := newTunnelDB(t)
	dir := fakeForwarder(t, model.TunnelEngineDalan, true)
	portal, err := svc.CreatePortal(dalanSpec("ir1", 8443), nil)
	if err != nil {
		t.Fatal(err)
	}
	says := func(st dalan.DalanStatus) tunnel.Status {
		st.At = time.Now().Unix()
		b, _ := json.Marshal(st)
		if err := os.WriteFile(forwarder.DalanStatusFile(dir, "ir1"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		status, err := svc.Status(portal.Id)
		if err != nil {
			t.Fatal(err)
		}
		return status
	}
	closed := []dalan.DalanWay{{Way: "https", State: dalan.WayClosed, Error: "connection refused"}, {Way: "ping", State: dalan.WayClosed}}
	got := says(dalan.DalanStatus{Ways: closed})
	if got.Connected || !strings.Contains(got.Error, "Nothing came over ping. HTTPS: connection refused. This tunnel has no CDN domain") {
		t.Fatalf("with no way open: %+v", got)
	}
	listenSocksOn(t, portal.RelayPort)
	got = says(dalan.DalanStatus{Sending: "udp", Receiving: "https"})
	if !got.Connected || got.Dalan == nil || got.Dalan.Sending != "udp" || got.Dalan.Receiving != "https" {
		t.Fatalf("with two ways: %+v", got)
	}
}

func TestWaysAreTestedOnlyOnADalanTunnelThatRuns(t *testing.T) {
	svc := newTunnelDB(t)
	dir := fakeForwarder(t, model.TunnelEngineDalan, true)
	portal, err := svc.CreatePortal(dalanSpec("ir1", 8443), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartDalanTest(portal.Id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a tunnel that does not report yet gave %v", err)
	}
	path := forwarder.DalanStatusFile(dir, "ir1")
	want := dalan.DalanWayTest{Way: "cdn", State: dalan.TestWorks, LatencyMs: 82, KB: 300}
	go func() { // the process of the tunnel
		for range 50 {
			st := dalan.DalanStatus{At: time.Now().Unix()}
			if _, err := os.Stat(path + ".ask"); err == nil {
				st.Test = &dalan.DalanTest{At: time.Now().Unix(), Ways: []dalan.DalanWayTest{want}}
			}
			b, _ := json.Marshal(st)
			_ = os.WriteFile(path+".new", b, 0o600)
			_ = os.Rename(path+".new", path)
			if st.Test != nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	time.Sleep(100 * time.Millisecond)
	if got, err := svc.StartDalanTest(portal.Id); err != nil || len(got.Ways) != 1 || got.Ways[0] != want {
		t.Fatalf("start: %+v, %v", got, err)
	}
	if got, err := svc.DalanTest(portal.Id); err != nil || len(got.Ways) != 1 || got.Ways[0] != want {
		t.Fatalf("read: %+v, %v", got, err)
	}
	if err := svc.SetEnable(portal.Id, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartDalanTest(portal.Id); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("a disabled tunnel gave %v", err)
	}
}
