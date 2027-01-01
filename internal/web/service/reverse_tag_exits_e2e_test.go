package service

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/tunnelroute"
	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/util/netproxy"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func startRealCore(t *testing.T, binary string, cfg *xray.Config) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binary, "run", "-c", path)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
}

// This server's own way out is a blackhole, so an answer can only have come through the other server.
func TestARealCoreTakesThePanelNodesAndDownloadsThroughAReverseTag(t *testing.T) {
	binary := os.Getenv("XRAY_E2E_BINARY")
	if binary == "" {
		t.Skip("set XRAY_E2E_BINARY to run against a real Xray")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	const id = "a17e367c-2074-4d3e-aaeb-fbef5dfde7e7"
	entry := &xray.Config{
		InboundConfigs: []xray.InboundConfig{{
			Listen: json_util.RawMessage(`"127.0.0.1"`), Port: port, Protocol: "vless", Tag: "in",
			Settings: json_util.RawMessage(fmt.Sprintf(`{"decryption":"none","clients":[{"id":%q,"email":"b","reverse":{"tag":"grday0"}}]}`, id)),
		}},
		OutboundConfigs: json_util.RawMessage(`[{"tag":"blocked","protocol":"blackhole"}]`),
		RouterConfig:    json_util.RawMessage(`{"rules":[]}`),
	}
	if err := tunnelroute.ApplyReverseSpeedtest(entry); err != nil {
		t.Fatal(err)
	}
	injectPanelEgress(entry, "grday0")
	injectNodeEgresses(entry, []*model.Node{{Id: 5, Enable: true, OutboundTag: "grday0"}})
	startRealCore(t, binary, entry)

	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "far side") }))
	t.Cleanup(far.Close)
	doors := map[string]string{}
	for _, in := range entry.InboundConfigs {
		if in.Tag == PanelEgressInboundTag || in.Tag == NodeEgressInboundTag(5) {
			doors[in.Tag] = fmt.Sprintf("socks5://127.0.0.1:%d", in.Port)
		}
	}
	if doors["download"], err = tunnelroute.ReverseProxyURL(entry, "grday0"); err != nil {
		t.Fatal(err)
	}
	if len(doors) != 3 {
		t.Fatalf("doors = %v, want the panel's, the node's and the download's", doors)
	}
	get := func(proxyURL string) (string, error) {
		client, err := netproxy.NewHTTPClient(proxyURL, 2*time.Second)
		if err != nil {
			return "", err
		}
		defer client.CloseIdleConnections()
		resp, err := client.Get(far.URL)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		return string(body), err
	}
	for name, door := range doors {
		if body, err := get(door); err == nil {
			t.Fatalf("%s got %q before the other server connected", name, body)
		}
	}

	startRealCore(t, binary, &xray.Config{
		OutboundConfigs: json_util.RawMessage(fmt.Sprintf(`[
			{"tag":"direct","protocol":"freedom","settings":{"finalRules":[{"action":"allow","ip":["127.0.0.1"]}]}},
			{"tag":"dial","protocol":"vless","settings":{"address":"127.0.0.1","port":%d,"id":%q,"encryption":"none","reverse":{"tag":"from-entry"}}}]`, port, id)),
		RouterConfig: json_util.RawMessage(`{"rules":[{"type":"field","inboundTag":["from-entry"],"outboundTag":"direct"}]}`),
	})
	for name, door := range doors {
		var body string
		for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(200 * time.Millisecond) {
			if body, err = get(door); err == nil || time.Now().After(deadline) {
				break
			}
		}
		if err != nil || body != "far side" {
			t.Fatalf("%s: body = %q, %v; want the answer of the far side", name, body, err)
		}
	}
}
