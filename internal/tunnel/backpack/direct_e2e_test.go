//go:build linux

package backpack

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/e2etest"
)

// Needs root, iproute2 and the real engine: DALAN_BACKPACK_E2E_BINARY=/path/to/backpack go test ./internal/tunnel/backpack/
func TestARealEngineCarriesTheRelayOverEveryDirectCarrier(t *testing.T) {
	bin := os.Getenv("DALAN_BACKPACK_E2E_BINARY")
	if bin == "" {
		t.Skip("DALAN_BACKPACK_E2E_BINARY is not set")
	}
	type options = map[string]any
	cases := []options{{"fec_data": 10, "fec_parity": 3, "fec_auth": true, "carrier": "sni"}}
	for _, carrier := range DirectCarriers {
		cases = append(cases, options{"carrier": carrier})
	}
	for i, opts := range cases {
		t.Run(fmt.Sprint(opts), func(t *testing.T) {
			t.Parallel()
			entryNS, exitNS := e2etest.TwoServers(t, fmt.Sprintf("b%d", i))
			entry := model.ServerTunnel{
				Id: 1, Name: "t1", Role: model.TunnelRolePortal, Engine: model.TunnelEngineBackpack, Mode: model.TunnelModeDirect,
				Enable: true, Address: e2etest.ExitIP, Port: 24001, RelayPort: 63500,
				UUID: "8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10",
			}
			exit := entry
			exit.Role = model.TunnelRoleBridge
			entry.Options, exit.Options = maps.Clone(opts), maps.Clone(opts)
			entry.Options["local_ip"], entry.Options["peer_ip"] = "10.10.5.1/30", "10.10.5.2"
			exit.Options["local_ip"], exit.Options["peer_ip"] = "10.10.5.2/30", "10.10.5.1"
			if EntryListens(entry) {
				entry.Address, exit.Address = e2etest.EntryIP, e2etest.EntryIP
			}
			exitLog := e2etest.Start(t, exitNS, NewSupervisor(bin, filepath.Join(t.TempDir(), "x")), exit)
			entryLog := e2etest.Start(t, entryNS, NewSupervisor(bin, filepath.Join(t.TempDir(), "e")), entry)
			dial, door := RelayEndpoints(entry)
			if door == "" {
				door = dial
			}
			if err := e2etest.Reach(t, entryNS, dial, exitNS, door); err != nil {
				t.Fatalf("%v\nentry: %s\nexit: %s", err, entryLog, exitLog)
			}
		})
	}
}
