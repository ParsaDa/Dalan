package service

import (
	"fmt"
	"net"
	"slices"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func choiceOf(t *testing.T, list []PortChoice, ports string) PortChoice {
	t.Helper()
	for _, c := range list {
		if c.Ports == ports {
			return c
		}
	}
	t.Fatalf("%s is not among %+v", ports, list)
	return PortChoice{}
}

func TestDalanPortsSayWhatIsBusyAndWho(t *testing.T) {
	svc := newTunnelDB(t)
	fakeForwarder(t, model.TunnelEngineDalan, true)
	if err := database.GetDB().Create(&model.Inbound{Port: 443, Remark: "main", Tag: "in-443", Protocol: model.VLESS}).Error; err != nil {
		t.Fatal(err)
	}
	spec := dalanSpec("ir1", 8443)
	spec.Options = map[string]any{"udpPorts": "20480-21503"}
	portal, err := svc.CreatePortal(spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	program, err := net.ListenPacket("udp", "127.0.0.1:0") // a program the panel knows nothing about
	if err != nil {
		t.Fatal(err)
	}
	defer program.Close()
	port := program.LocalAddr().(*net.UDPAddr).Port
	around := fmt.Sprintf("%d-%d", port-5, port+5)

	got, err := svc.DalanPorts("2053", around, 0)
	if err != nil {
		t.Fatal(err)
	}
	if c := choiceOf(t, got.HTTPS, "443"); c.Free || c.By != `the inbound "main"` {
		t.Errorf("443: %+v", c)
	}
	if c := choiceOf(t, got.HTTPS, "8443"); !c.Free || !slices.Equal(c.SharedWith, []string{"ir1"}) {
		t.Errorf("8443: %+v", c)
	}
	if c := choiceOf(t, got.UDP, "20480-21503"); !c.Free || !slices.Equal(c.SharedWith, []string{"ir1"}) {
		t.Errorf("the range of the tunnel: %+v", c)
	}
	if c := choiceOf(t, got.UDP, around); c.Free || !strings.Contains(c.By, fmt.Sprintf("on port %d", port)) {
		t.Errorf("a range over another program: %+v", c)
	}
	spec = dalanSpec("ir2", 8500)
	spec.Options = map[string]any{"udpPorts": around}
	if _, err := svc.CreatePortal(spec, nil); err == nil || !strings.Contains(err.Error(), "partly used") {
		t.Errorf("a tunnel was made over the ports of another program: %v", err)
	}

	own, err := svc.DalanPorts("", "", portal.Id) // while editing, a tunnel's own ports are free to it
	if err != nil {
		t.Fatal(err)
	}
	if c := choiceOf(t, own.HTTPS, "8443"); !c.Free {
		t.Errorf("8443 for its own tunnel: %+v", c)
	}
	if c := choiceOf(t, own.UDP, "20480-21503"); !c.Free {
		t.Errorf("its own range: %+v", c)
	}
}

func TestDalanPortsRefuseWhatIsNoPort(t *testing.T) {
	svc := newTunnelDB(t)
	for _, in := range [][2]string{{"0", ""}, {"70000", ""}, {"abc", ""}, {"", "20480"}, {"", "30000-20000"}, {"", "20000-40000"}} {
		if got, err := svc.DalanPorts(in[0], in[1], 0); err == nil {
			t.Errorf("%q and %q gave %+v", in[0], in[1], got)
		}
	}
}

func TestDalanWithoutHTTPSLeavesItsPortAlone(t *testing.T) {
	svc := newTunnelDB(t)
	fakeForwarder(t, model.TunnelEngineDalan, true)
	if err := database.GetDB().Create(&model.Inbound{Port: 8443, Tag: "in-8443", Protocol: model.VLESS}).Error; err != nil {
		t.Fatal(err)
	}
	spec := dalanSpec("ir1", 8443)
	spec.Transport = "udp"
	portal, err := svc.CreatePortal(spec, nil)
	if err != nil {
		t.Fatalf("UDP alone opens no TCP port, yet: %v", err)
	}
	if _, err := svc.Update(portal.Id, TunnelEdit{Address: portal.Address, Port: 8443, Transport: "auto"}); err == nil || !strings.Contains(err.Error(), "port 8443 is already used") {
		t.Fatalf("turning HTTPS on over a taken port: %v", err)
	}
}
