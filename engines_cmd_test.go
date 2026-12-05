package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

func TestEngineReportSaysWhyEachEngineWasNotInstalled(t *testing.T) {
	got := engineReport([]service.EngineInstall{
		{Label: "BackPack", Version: "v2.0.0", Installed: true},
		{Label: "Rakhsh", Version: "v0.1.0", Err: errors.New("dial tcp 140.82.112.3:443: i/o timeout")},
		{Label: "Tor", Version: "16.0.3", Err: errors.New("download https://dist.torproject.org/x: status 404")},
	})
	for _, want := range []string{
		"BackPack v2.0.0", "not installed", "from the panel",
		"Rakhsh: dial tcp 140.82.112.3:443: i/o timeout", "Tor: download https://dist.torproject.org/x: status 404",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q (a missing BackPack went unexplained in 0.7.8):\n%s", want, got)
		}
	}
}

func TestEngineReportSaysNothingIsMissingWhenEverythingIsInstalled(t *testing.T) {
	got := engineReport([]service.EngineInstall{
		{Label: "BackPack", Version: "v2.0.0", Installed: true},
		{Label: "Tor", Version: "16.0.1", Installed: true},
	})
	if strings.Contains(got, "not installed") || !strings.Contains(got, "BackPack v2.0.0, Tor 16.0.1") {
		t.Fatalf("report = %q, want the ready engines and no missing notice", got)
	}
}

func TestTheInstallScriptCanSendEngineDownloadsThroughAProxyOrLink(t *testing.T) {
	t.Setenv("XUI_ENGINE_PROXY", "  socks5://127.0.0.1:1080 ")
	if got := engineRouteFromEnv(); got.Via != service.RouteLink || got.Value != "socks5://127.0.0.1:1080" {
		t.Fatalf("route = %+v, want the proxy as a link route", got)
	}
	t.Setenv("XUI_ENGINE_PROXY", "")
	if got := engineRouteFromEnv(); got.Via != service.RoutePanel {
		t.Fatalf("route = %+v, want the panel's own setting when the variable is empty", got)
	}
}
