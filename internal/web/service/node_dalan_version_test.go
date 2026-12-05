package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestTheHeartbeatKeepsTheNodesDalanVersionBesideItsUpstreamOne(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"obj":{"cpuPct":1,"panelVersion":"3.11.0","dalanVersion":"0.7.9","country":"NL"}}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	n := &model.Node{Id: 1, Scheme: "http", Address: u.Hostname(), Port: port, BasePath: "/", Enable: true, AllowPrivateAddress: true}
	patch, err := (&NodeService{}).Probe(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	if patch.Country != "NL" {
		t.Fatalf("patch country = %q, want the NL the node chose in its setup", patch.Country)
	}
	if patch.PanelVersion != "3.11.0" || patch.DalanVersion != "0.7.9" {
		t.Fatalf("patch versions = panel %q dalan %q; the node card compares the Dalan one with the latest release", patch.PanelVersion, patch.DalanVersion)
	}
	if ui := patch.ToUI(true); ui.DalanVersion != "0.7.9" {
		t.Fatalf("probe result shows Dalan version %q, want 0.7.9", ui.DalanVersion)
	}
}

func TestTheHeartbeatTeachesTheMainPanelTheCountryANodeChoseForItself(t *testing.T) {
	newTunnelDB(t)
	blank := &model.Node{Name: "nl1", Scheme: "http", Address: "127.0.0.1", Port: 1, BasePath: "/", Enable: true}
	chosen := &model.Node{Name: "de2", Scheme: "http", Address: "127.0.0.1", Port: 2, BasePath: "/", Enable: true, Country: "DE"}
	for _, n := range []*model.Node{blank, chosen} {
		if err := database.GetDB().Create(n).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := &NodeService{}
	for _, n := range []*model.Node{blank, chosen} {
		if err := svc.UpdateHeartbeat(n.Id, HeartbeatPatch{Status: "online", Country: "NL"}); err != nil {
			t.Fatal(err)
		}
	}
	var got []model.Node
	database.GetDB().Order("id").Find(&got)
	if got[0].Country != "NL" || got[1].Country != "DE" {
		t.Fatalf("countries = %q, %q; want the node's own NL where the main panel had none, and DE kept", got[0].Country, got[1].Country)
	}
}
