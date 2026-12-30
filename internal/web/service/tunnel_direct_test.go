package service

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func freeTCPPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func directFixture(t *testing.T) (*TunnelService, *fakeTunnelNode, *model.ServerTunnel) {
	t.Helper()
	svc := newTunnelDB(t)
	fakeBackpack(t)
	fake, node := newFakeTunnelNode(t)
	portal, err := svc.CreateOnNode(node.Id, nodeBackpackSpec(), nil, "")
	if err != nil {
		t.Fatalf("CreateOnNode: %v", err)
	}
	return svc, fake, portal
}

func directInput(port int) DirectInput {
	return DirectInput{Remark: "Frankfurt direct", Port: port, Clients: model.DirectClientsAll}
}

type directLinkPart struct {
	XHTTP struct {
		Path     string `json:"path"`
		Mode     string `json:"mode"`
		Download struct {
			Address string `json:"address"`
			Port    int    `json:"port"`
			XHTTP   struct {
				Path string `json:"path"`
			} `json:"xhttpSettings"`
			Reality struct {
				ServerName string `json:"serverName"`
				PublicKey  string `json:"publicKey"`
				ShortId    string `json:"shortId"`
			} `json:"realitySettings"`
		} `json:"downloadSettings"`
	} `json:"xhttpSettings"`
}

func directInbound(t *testing.T, id int) (*model.Inbound, directLinkPart, DirectValues) {
	t.Helper()
	ib, err := (&InboundService{}).GetInbound(id)
	if err != nil {
		t.Fatalf("GetInbound(%d): %v", id, err)
	}
	var part directLinkPart
	if err := json.Unmarshal([]byte(ib.StreamSettings), &part); err != nil {
		t.Fatal(err)
	}
	return ib, part, directValuesOf(ib.StreamSettings)
}

func addClients(t *testing.T, emails ...string) {
	t.Helper()
	inbounds := &InboundService{}
	home, _, err := inbounds.AddInbound(&model.Inbound{
		UserId: 1, Remark: "home", Enable: false, Port: freeTCPPort(t), Protocol: model.VLESS,
		Settings: `{"clients": [], "decryption": "none"}`, StreamSettings: `{"network":"tcp","security":"none"}`, Sniffing: "{}",
	})
	if err != nil {
		t.Fatalf("AddInbound: %v", err)
	}
	for _, email := range emails {
		_, err := (&ClientService{}).Create(inbounds, &ClientCreatePayload{
			Client: model.Client{Email: email, Enable: true}, InboundIds: []int{home.Id},
		})
		if err != nil {
			t.Fatalf("Create %s: %v", email, err)
		}
	}
}

func directEmails(t *testing.T, inboundID int) []string {
	t.Helper()
	ib, _, _ := directInbound(t, inboundID)
	clients, err := (&InboundService{}).GetClients(ib)
	if err != nil {
		t.Fatal(err)
	}
	emails := clientEmailsFromClients(clients)
	slices.Sort(emails)
	return emails
}

// realityLookalike answers TLS for a name, as a REALITY listener's target does for a stranger.
func realityLookalike(t *testing.T, name string) int {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, DNSNames: []string{name},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() { defer conn.Close(); _ = conn.(*tls.Conn).Handshake() }()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

func quickDirectChecks(t *testing.T) {
	t.Helper()
	wait, every := directCheckWait, directCheckEvery
	directCheckWait, directCheckEvery = 200*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() { directCheckWait, directCheckEvery = wait, every })
}

func TestTurningDirectDownloadOnMakesTheInboundAbroadAndCarriesItsPort(t *testing.T) {
	svc, fake, portal := directFixture(t)
	port := freeTCPPort(t)
	in := directInput(port)
	in.TotalGB, in.Days = 1.5, 30
	d, err := svc.SaveDirect(portal.Id, 1, in)
	if err != nil {
		t.Fatalf("SaveDirect: %v", err)
	}
	row := stored(t, portal.Id)
	want := []string{"443=127.0.0.1:2096", directForward(port)}
	if !reflect.DeepEqual(row.ForwardPorts, want) || row.Direct == nil || row.Direct.InboundId != d.InboundId || row.Direct.Ready {
		t.Fatalf("tunnel = %v %+v, want ports %v and a direct download not ready yet", row.ForwardPorts, row.Direct, want)
	}
	if bridge := lastBridge(t, fake); bridge.Name != portal.Name || len(fake.links) != 2 {
		t.Fatalf("the node was sent %d links, want its end sent again", len(fake.links))
	}
	ib, link, values := directInbound(t, d.InboundId)
	if ib.NodeID == nil || *ib.NodeID != portal.NodeId || ib.Port != port || ib.Total != 3<<29 || ib.ShareAddr != portal.Address || ib.ShareAddrStrategy != "custom" {
		t.Fatalf("inbound = %+v, want it on the node with uploads sent to this server", ib)
	}
	if left := time.Until(time.UnixMilli(ib.ExpiryTime)); left < 29*24*time.Hour || left > 30*24*time.Hour {
		t.Fatalf("the inbound ends in %v, want 30 days", left)
	}
	down := link.XHTTP.Download
	if down.Address != "127.0.0.1" || down.Port != port || down.XHTTP.Path != values.Path || down.Reality.PublicKey != values.PublicKey ||
		down.Reality.ShortId != values.ShortId || down.Reality.ServerName != "www.speedtest.net" || values.PublicKey == "" {
		t.Fatalf("download part = %+v, want the node's address and the inbound's own path and keys %+v", down, values)
	}
}

func TestANodeThatRefusesThePortLeavesNoInboundBehind(t *testing.T) {
	svc, fake, portal := directFixture(t)
	fake.mu.Lock()
	fake.fail = true
	fake.mu.Unlock()
	if _, err := svc.SaveDirect(portal.Id, 1, directInput(freeTCPPort(t))); err == nil || !strings.Contains(err.Error(), "node did not take") {
		t.Fatalf("SaveDirect error = %v, want the node's refusal", err)
	}
	var left int64
	database.GetDB().Model(&model.Inbound{}).Count(&left)
	if row := stored(t, portal.Id); left != 0 || row.Direct != nil || len(row.ForwardPorts) != 1 {
		t.Fatalf("%d inbounds left, tunnel %v %+v; want everything as before", left, row.ForwardPorts, row.Direct)
	}
}

func TestDirectDownloadRefusesAPortAnotherTunnelListensOn(t *testing.T) {
	svc, _, portal := directFixture(t)
	for _, tc := range []struct {
		name string
		port int
		want string
	}{
		{"a forwarded port", 443, `the tunnel "bp1"`},
		{"a tunnel's own port", portal.Port, `the tunnel "bp1"`},
		{"out of range", 70000, "between 1 and 65535"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.SaveDirect(portal.Id, 1, directInput(tc.port))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("SaveDirect on %d: %v, want %q", tc.port, err, tc.want)
			}
		})
	}
}

func TestListensOnReadsEveryWayAForwardIsWritten(t *testing.T) {
	for _, tc := range []struct {
		forward string
		port    int
		want    bool
	}{
		{"443", 443, true},
		{"0.0.0.0:443=127.0.0.1:2096", 443, true},
		{"443=127.0.0.1:2096", 2096, false},
		{"400-450=2096", 443, true},
		{"400-450=2096", 451, false},
		{"443=127.0.0.1:2096/udp", 443, false},
	} {
		if got := listensOn(tc.forward, tc.port); got != tc.want {
			t.Errorf("listensOn(%q, %d) = %v, want %v", tc.forward, tc.port, got, tc.want)
		}
	}
}

func TestTunnelsThatCannotCarryADirectDownloadSaySo(t *testing.T) {
	base := model.ServerTunnel{Role: model.TunnelRolePortal, NodeId: 3, Engine: model.TunnelEngineBackpack, Transport: "tcpmux"}
	for name, tc := range map[string]struct {
		change func(*model.ServerTunnel)
		want   string
	}{
		"both ends from here": {func(*model.ServerTunnel) {}, ""},
		"other end unknown":   {func(t *model.ServerTunnel) { t.NodeId = 0 }, "made from this panel"},
		"exit end":            {func(t *model.ServerTunnel) { t.Role = model.TunnelRoleBridge }, "entry end"},
		"backpack PROXY":      {func(t *model.ServerTunnel) { t.Options = map[string]any{"proxy_protocol": true} }, "PROXY header"},
		"c-tunnel PROXY": {func(t *model.ServerTunnel) {
			t.Engine, t.Transport, t.Options = model.TunnelEngineCTunnel, "tcp", map[string]any{"realClientIp": "on"}
		}, "PROXY header"},
		"shabdiz": {func(t *model.ServerTunnel) { t.Engine, t.Transport = model.TunnelEngineRakhsh, "shabdiz-udp" }, "one UDP port"},
	} {
		t.Run(name, func(t *testing.T) {
			tun := base
			tc.change(&tun)
			err := directBlocked(&tun)
			if (tc.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("directBlocked = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestClientsGetTheDirectConfigOnlyAfterThePortAnswered(t *testing.T) {
	svc, _, portal := directFixture(t)
	quickDirectChecks(t)
	addClients(t, "ali", "sara")
	if _, err := (&ClientService{}).AddToGroup([]string{"sara"}, "VIP"); err != nil {
		t.Fatal(err)
	}
	d, err := svc.SaveDirect(portal.Id, 1, directInput(freeTCPPort(t)))
	if err != nil {
		t.Fatalf("SaveDirect: %v", err)
	}
	got, err := svc.CheckDirect(context.Background(), portal.Id)
	if err != nil || got.Problem != directProblemPort || got.Ready || len(directEmails(t, d.InboundId)) != 0 {
		t.Fatalf("closed port: %+v %v, clients %v; want problem port and nobody added", got, err, directEmails(t, d.InboundId))
	}

	// The panel runs on the same machine as the "node" here, so one listener stands for both ways.
	in := directInput(realityLookalike(t, "www.speedtest.net"))
	setDirectPort(t, portal.Id, d.InboundId, in.Port)
	got, err = svc.CheckDirect(context.Background(), portal.Id)
	if err != nil || !got.Ready || got.Problem != "" {
		t.Fatalf("open port: %+v %v, want it ready", got, err)
	}
	if emails := directEmails(t, d.InboundId); !reflect.DeepEqual(emails, []string{"ali", "sara"}) {
		t.Fatalf("clients = %v, want both", emails)
	}

	in.Clients, in.Group = model.DirectClientsGroup, "VIP"
	if _, err := svc.SaveDirect(portal.Id, 1, in); err != nil {
		t.Fatalf("SaveDirect for a group: %v", err)
	}
	if emails := directEmails(t, d.InboundId); !reflect.DeepEqual(emails, []string{"sara"}) {
		t.Fatalf("clients = %v, want only the group", emails)
	}
}

// setDirectPort moves a direct download onto a port that is already taken by the test's own listener.
func setDirectPort(t *testing.T, tunnelID, inboundID, port int) {
	t.Helper()
	row := stored(t, tunnelID)
	row.ForwardPorts = withDirectForward(row.ForwardPorts, row.Direct, &model.DirectDownload{Port: port})
	row.Direct.Port = port
	if err := database.GetDB().Save(&row).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&model.Inbound{}).Where("id = ?", inboundID).Update("port", port).Error; err != nil {
		t.Fatal(err)
	}
}

func TestAnotherProgramOnThePortIsNotTakenForTheInbound(t *testing.T) {
	port := realityLookalike(t, "panel.example.com")
	if got := directProbe(context.Background(), "127.0.0.1", port, "www.speedtest.net", "none", "wrong"); got != "wrong" {
		t.Fatalf("probe = %q, want the wrong certificate noticed", got)
	}
	if got := directProbe(context.Background(), "127.0.0.1", port, "panel.example.com", "none", "wrong"); got != "" {
		t.Fatalf("probe = %q, want the right certificate accepted", got)
	}
}

func TestEditingTheTunnelKeepsTheDirectPort(t *testing.T) {
	svc, _, portal := directFixture(t)
	port := freeTCPPort(t)
	if _, err := svc.SaveDirect(portal.Id, 1, directInput(port)); err != nil {
		t.Fatalf("SaveDirect: %v", err)
	}
	edit := TunnelEdit{Address: portal.Address, Port: portal.Port, Transport: "tcpmux", ForwardPorts: []string{"8080"}}
	if _, err := svc.Update(portal.Id, edit); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if row := stored(t, portal.Id); !reflect.DeepEqual(row.ForwardPorts, []string{"8080", directForward(port)}) || row.Direct == nil {
		t.Fatalf("ports = %v, direct = %+v; want the direct port kept", row.ForwardPorts, row.Direct)
	}
	edit.Options = map[string]any{"proxy_protocol": true}
	if _, err := svc.Update(portal.Id, edit); err == nil || !strings.Contains(err.Error(), "PROXY") {
		t.Fatalf("Update turning PROXY on = %v, want a refusal", err)
	}
}

func TestSavingTheInboundKeepsItsDownloadPartRight(t *testing.T) {
	svc, _, portal := directFixture(t)
	d, err := svc.SaveDirect(portal.Id, 1, directInput(freeTCPPort(t)))
	if err != nil {
		t.Fatalf("SaveDirect: %v", err)
	}
	inbounds := &InboundService{}
	ib, _, _ := directInbound(t, d.InboundId)
	ib.StreamSettings = strings.ReplaceAll(ib.StreamSettings, `"www.speedtest.net"`+"\n", `"dl.example.com"`+"\n")
	if _, _, err := inbounds.UpdateInbound(ib); err != nil {
		t.Fatalf("UpdateInbound: %v", err)
	}
	if _, link, values := directInbound(t, d.InboundId); values.ServerName != "dl.example.com" || link.XHTTP.Download.Reality.ServerName != "dl.example.com" {
		t.Fatalf("inbound answers as %q and the link downloads as %q, want both dl.example.com", values.ServerName, link.XHTTP.Download.Reality.ServerName)
	}
	ib, _, _ = directInbound(t, d.InboundId)
	ib.Port++
	if _, _, err := inbounds.UpdateInbound(ib); err == nil || !strings.Contains(err.Error(), "tunnel card") {
		t.Fatalf("moving the port in Inbounds = %v, want it sent to the tunnel card", err)
	}
}

func TestMovingTheDirectPortMovesBothEnds(t *testing.T) {
	svc, _, portal := directFixture(t)
	first := freeTCPPort(t)
	d, err := svc.SaveDirect(portal.Id, 1, directInput(first))
	if err != nil {
		t.Fatalf("SaveDirect: %v", err)
	}
	_, _, before := directInbound(t, d.InboundId)
	second := freeTCPPort(t)
	if _, err := svc.SaveDirect(portal.Id, 1, directInput(second)); err != nil {
		t.Fatalf("SaveDirect: %v", err)
	}
	ib, link, after := directInbound(t, d.InboundId)
	row := stored(t, portal.Id)
	if ib.Port != second || link.XHTTP.Download.Port != second || !slices.Contains(row.ForwardPorts, directForward(second)) || slices.Contains(row.ForwardPorts, directForward(first)) {
		t.Fatalf("inbound %d, link %d, forwards %v; want all on %d", ib.Port, link.XHTTP.Download.Port, row.ForwardPorts, second)
	}
	if after != before {
		t.Fatalf("values changed from %+v to %+v without New values", before, after)
	}
}

func TestSwitchingOffOrDeletingTheInboundTakesThePortOut(t *testing.T) {
	for name, off := range map[string]func(*TunnelService, int, int) error{
		"switched off": func(svc *TunnelService, tunnelID, _ int) error { return svc.StopDirect(tunnelID) },
		"deleted in Inbounds, then the watch job": func(svc *TunnelService, _, inboundID int) error {
			_, err := (&InboundService{}).DelInbound(inboundID)
			svc.SweepDirect()
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			svc, fake, portal := directFixture(t)
			d, err := svc.SaveDirect(portal.Id, 1, directInput(freeTCPPort(t)))
			if err != nil {
				t.Fatalf("SaveDirect: %v", err)
			}
			sent := len(fake.links)
			if err := off(svc, portal.Id, d.InboundId); err != nil {
				t.Fatal(err)
			}
			var left int64
			database.GetDB().Model(&model.Inbound{}).Count(&left)
			if row := stored(t, portal.Id); left != 0 || row.Direct != nil || !reflect.DeepEqual(row.ForwardPorts, portal.ForwardPorts) || len(fake.links) != sent+1 {
				t.Fatalf("inbounds %d, ports %v, direct %+v, links %d; want all of it gone at both ends", left, row.ForwardPorts, row.Direct, len(fake.links)-sent)
			}
		})
	}
}

func TestThePortGoesOnceTheNodeIsBack(t *testing.T) {
	svc, fake, portal := directFixture(t)
	if _, err := svc.SaveDirect(portal.Id, 1, directInput(freeTCPPort(t))); err != nil {
		t.Fatalf("SaveDirect: %v", err)
	}
	setFail := func(v bool) { fake.mu.Lock(); fake.fail = v; fake.mu.Unlock() }
	setFail(true)
	if err := svc.StopDirect(portal.Id); err != nil {
		t.Fatalf("StopDirect with the node away: %v", err)
	}
	if row := stored(t, portal.Id); row.Direct == nil || row.Direct.InboundId != 0 {
		t.Fatalf("direct = %+v, want it waiting for the node", row.Direct)
	}
	setFail(false)
	svc.SweepDirect()
	if row := stored(t, portal.Id); row.Direct != nil || len(row.ForwardPorts) != 1 {
		t.Fatalf("direct = %+v, ports %v; want them gone", row.Direct, row.ForwardPorts)
	}
}

func TestDeletingTheTunnelDeletesItsDirectInbound(t *testing.T) {
	svc, _, portal := directFixture(t)
	if _, err := svc.SaveDirect(portal.Id, 1, directInput(freeTCPPort(t))); err != nil {
		t.Fatalf("SaveDirect: %v", err)
	}
	if err := svc.Delete(portal.Id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	var left int64
	if database.GetDB().Model(&model.Inbound{}).Count(&left); left != 0 {
		t.Fatalf("%d inbounds left, want none", left)
	}
}

func TestTheDirectFormOffersAPortFreeOnBothServers(t *testing.T) {
	svc, _, portal := directFixture(t)
	if err := database.GetDB().Create(&model.Inbound{Tag: "n-2087", Port: 2087, Protocol: "vless", NodeID: &portal.NodeId}).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Create(&model.Inbound{Tag: "in-2096", Port: 2096, Protocol: "vless"}).Error; err != nil {
		t.Fatal(err)
	}
	form, err := svc.DirectForm(portal.Id, false)
	if err != nil {
		t.Fatalf("DirectForm: %v", err)
	}
	if form.On || form.Port != 2083 || form.DownloadAddress != "127.0.0.1" || form.Values.PrivateKey == "" {
		t.Fatalf("form = %+v, want port 2083 and fresh values", form)
	}
	if _, err := form.Values.checked(); err != nil {
		t.Fatalf("the offered values are refused: %v", err)
	}
}
