package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestTheHeartbeatKeepsTheNodesDalanVersionBesideItsUpstreamOne(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"obj":{"cpuPct":1,"panelVersion":"3.11.0","dalanVersion":"0.7.9"}}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	n := &model.Node{Id: 1, Scheme: "http", Address: u.Hostname(), Port: port, BasePath: "/", Enable: true, AllowPrivateAddress: true}
	patch, err := (&NodeService{}).Probe(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	if patch.PanelVersion != "3.11.0" || patch.DalanVersion != "0.7.9" {
		t.Fatalf("patch versions = panel %q dalan %q; the node card compares the Dalan one with the latest release", patch.PanelVersion, patch.DalanVersion)
	}
	if ui := patch.ToUI(true); ui.DalanVersion != "0.7.9" {
		t.Fatalf("probe result shows Dalan version %q, want 0.7.9", ui.DalanVersion)
	}
}
