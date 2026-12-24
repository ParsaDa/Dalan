//go:build linux

package rakhsh

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/e2etest"
)

// Needs root and iproute2 besides the engine that e2eBinary asks for.
func TestARealEngineCarriesTrafficOverEveryCarrier(t *testing.T) {
	bin := e2eBinary(t)
	for i, carrier := range Carriers {
		if carrier == "shabdiz-gre6" {
			continue // the simulated servers have IPv4 only
		}
		for _, mode := range []string{model.TunnelModeReverse, model.TunnelModeDirect} {
			t.Run(mode+"/"+carrier, func(t *testing.T) {
				t.Parallel()
				entryNS, exitNS := e2etest.TwoServers(t, "r"+string(rune('a'+i))+mode[:1])
				entry, exit := e2ePair(t, mode, carrier, "9001=127.0.0.1:9002", 7000)
				entry.RelayPort, exit.RelayPort = 63500, 63500
				address := e2etest.EntryIP
				if mode == model.TunnelModeDirect {
					address = e2etest.ExitIP
				}
				entry.Address, exit.Address = address, address
				if slices.Contains(RawCarriers, carrier) {
					// Both ends store the same option: the address of the end that dials.
					dialler := map[string]string{e2etest.EntryIP: e2etest.ExitIP, e2etest.ExitIP: e2etest.EntryIP}[address]
					entry.Options["peer_ip"] = dialler
				}
				if IsDatagram(carrier) {
					entry.ForwardPorts = []string{"9001=127.0.0.1:9002/udp"}
					exit.ForwardPorts, entry.RelayPort, exit.RelayPort = entry.ForwardPorts, 0, 0
				}
				exitLog := e2etest.Start(t, exitNS, NewSupervisor(bin, filepath.Join(t.TempDir(), "x")), exit)
				entryLog := e2etest.Start(t, entryNS, NewSupervisor(bin, filepath.Join(t.TempDir(), "e")), entry)
				reach, dial, door := e2etest.Reach, "127.0.0.1:63500", "127.0.0.1:63500"
				if IsDatagram(carrier) {
					reach, dial, door = e2etest.ReachUDP, "127.0.0.1:9001", "127.0.0.1:9002"
				}
				if err := reach(t, entryNS, dial, exitNS, door); err != nil {
					t.Fatalf("%v\nentry: %s\nexit: %s", err, entryLog, exitLog)
				}
			})
		}
	}
}
