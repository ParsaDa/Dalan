//go:build linux

package forwarder

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/e2etest"
)

// Needs root, iproute2 and the real engine with its helper beside it:
// DALAN_CTUNNEL_E2E_BINARY=/path/to/ctunnel go test ./internal/tunnel/forwarder/
func TestARealCTunnelCarriesTheRelayInBothDirections(t *testing.T) {
	bin := os.Getenv("DALAN_CTUNNEL_E2E_BINARY")
	if bin == "" {
		t.Skip("DALAN_CTUNNEL_E2E_BINARY is not set")
	}
	start := func(t *testing.T, ns string, tun model.ServerTunnel) *bytes.Buffer {
		dir := filepath.Join(t.TempDir(), "tunnels")
		return e2etest.Start(t, ns, ctunnelEngine.NewSupervisor(bin, dir), tun)
	}
	type options = map[string]any
	cases := []struct {
		transport string
		options   options
	}{
		{"game-udp", nil},
		{"game-udp", options{"interface": "off"}},
		{"game-fec", options{"fec": "adaptive"}},
		{"game-dup", nil},
		{"game-dtls", nil},
		{"game-kcp", nil},
		{"wg-stealth", nil},
		{"rudp-fec", nil},
		{"faketcp", options{"handshake": "on"}},
		{"icmp", nil},
		{"stealth-tcp", options{"encrypt": "on"}},
		{"stealth-ws", nil},
		{"tcp", options{"encrypt": "on", "encryptPadding": "64", "encryptJitter": "5"}},
		{"tcpmux", nil},
		{"pck", nil},
		{"ws", options{"encrypt": "on"}},
		{"wsmux", nil},
		{"wss", options{"encrypt": "on", "sni": "cdn.example.com"}},
		{"wssmux", nil},
		{"quic-datagram", options{"quicCongestion": "bbr", "quicObfuscate": "on", "fec": "adaptive"}},
		{"udp", nil},
		{"udpmux", nil},
	}
	for i, tc := range cases {
		for _, mode := range []string{model.TunnelModeReverse, model.TunnelModeDirect} {
			t.Run(fmt.Sprintf("%s %s %v", mode, tc.transport, tc.options), func(t *testing.T) {
				t.Parallel()
				entryNS, exitNS := e2etest.TwoServers(t, fmt.Sprintf("%d%s", i, mode[:1]))
				entry := model.ServerTunnel{
					Name: "t1", Role: model.TunnelRolePortal, Engine: model.TunnelEngineCTunnel, Mode: mode, Enable: true,
					Address: e2etest.EntryIP, Port: 24001, Transport: tc.transport, RelayPort: 63500,
					EngineSecret: ctunnelSecret, Options: options{},
				}
				dialer := e2etest.ExitIP
				if mode == model.TunnelModeDirect {
					entry.Address, dialer = e2etest.ExitIP, e2etest.EntryIP
				}
				for k, v := range tc.options {
					entry.Options[k] = v
				}
				// The form leaves the dialling address empty wherever the engine can do without it.
				if Validate(entry) != nil {
					entry.Options["dialerIp"] = dialer
				}
				exit := entry
				exit.Role = model.TunnelRoleBridge
				dial, door := RelayEndpoints(entry)
				if door == "" {
					door = "127.0.0.1:63500"
				}
				entryLog, exitLog := start(t, entryNS, entry), start(t, exitNS, exit)

				if err := e2etest.Reach(t, entryNS, dial, exitNS, door); err != nil {
					t.Fatalf("the relay did not answer at %s: %v\nentry: %s\nexit: %s", dial, err, entryLog, exitLog)
				}
			})
		}
	}
}
