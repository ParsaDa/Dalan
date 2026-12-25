package tunnelroute

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func runCore(t *testing.T, binary string, cfg *xray.Config) {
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

func TestARealCoreCarriesTheSpeedTestThroughAReverseTunnel(t *testing.T) {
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
	// Both ends block private addresses and send the rest out, as the panel's own template does.
	routing := json_util.RawMessage(`{"rules":[{"type":"field","ip":["127.0.0.0/8"],"outboundTag":"blocked"}]}`)
	portal := &xray.Config{
		InboundConfigs: []xray.InboundConfig{{
			Listen: json_util.RawMessage(`"127.0.0.1"`), Port: port, Protocol: "vless", Tag: "in",
			Settings: json_util.RawMessage(fmt.Sprintf(`{"decryption":"none","clients":[{"id":%q,"email":"b","reverse":{"tag":"to-exit"}}]}`, id)),
		}},
		OutboundConfigs: json_util.RawMessage(`[{"tag":"direct","protocol":"freedom"},{"tag":"blocked","protocol":"blackhole"}]`),
		RouterConfig:    routing,
	}
	bridge := &xray.Config{
		OutboundConfigs: json_util.RawMessage(fmt.Sprintf(`[{"tag":"direct","protocol":"freedom"},{"tag":"blocked","protocol":"blackhole"},
			{"tag":"dial","protocol":"vless","settings":{"address":"127.0.0.1","port":%d,"id":%q,"encryption":"none","reverse":{"tag":"from-entry"}}}]`, port, id)),
		RouterConfig: routing,
	}
	for _, cfg := range []*xray.Config{portal, bridge} {
		if err := ApplyReverseSpeedtest(cfg); err != nil {
			t.Fatal(err)
		}
		runCore(t, binary, cfg)
	}
	var responders speedtest.Responders
	if err := responders.Sync([]string{ReverseSpeedtestAddr()}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = responders.Sync(nil) })

	dial, err := ReverseSpeedtestDial(portal, "to-exit")
	if err != nil {
		t.Fatal(err)
	}
	cfg := speedtest.DefaultConfig()
	cfg.Dial, cfg.LinkAddr, cfg.Phase = dial, ReverseSpeedtestAddr(), 2*time.Second
	res, err := speedtest.Run(context.Background(), cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.PingMs <= 0 || res.DownMbps <= 0 || res.UpMbps <= 0 {
		t.Fatalf("result = %+v, want ping, download and upload", res)
	}
	t.Logf("%+v", res)
}
