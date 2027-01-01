package tunnel

import (
	"slices"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

// ListensOnPort tells whether this end opens its port here: a reverse portal does, and so does the exit end of
// a direct tunnel. A management rider shares its parent's port and opens none.
func ListensOnPort(t model.ServerTunnel) bool {
	if t.Engine == model.TunnelEngineBackpack && t.Mode == model.TunnelModeDirect {
		return backpack.EntryListens(t) == (t.Role == model.TunnelRolePortal)
	}
	if t.Mode == model.TunnelModeDirect {
		return t.Role == model.TunnelRoleBridge
	}
	return t.Role == model.TunnelRolePortal && t.ParentId == 0
}

// TakesPort tells whether this end keeps the tunnel's port from others. The Dalan Tunnel opens it for HTTPS only.
func TakesPort(t model.ServerTunnel) bool {
	return ListensOnPort(t) && (t.Engine != model.TunnelEngineDalan || PortNetwork(t) != "")
}

// TakenPorts are the ports this end keeps from others. A Dalan Tunnel can have a backup port, and one that connects
// from both servers keeps a port at the end that dials as well.
func TakenPorts(t model.ServerTunnel) []int {
	if !TakesPort(t) {
		if back := forwarder.DalanBackPort(t); back > 0 && !ListensOnPort(t) && t.ParentId == 0 {
			return []int{back}
		}
		return nil
	}
	if backup := forwarder.DalanBackupPort(t); backup > 0 {
		return []int{t.Port, backup}
	}
	return []int{t.Port}
}

// SharesPort tells whether the tunnels of an engine answer on one port together, since one process runs them all.
func SharesPort(engine string) bool {
	return engine == model.TunnelEngineDalan || engine == model.TunnelEngineDNS
}

// overTCP and overUDP are the methods whose listening end is an ordinary socket on the tunnel's port.
var (
	overTCP = map[string][]string{
		model.TunnelEngineBackpack: {"tcp", "tcpmux", "stealth", "ws", "wss", "wsmux", "wssmux", "sudoku", "ledger", "tide", "chameleon", "vision", "xhttp", "native"},
		model.TunnelEngineCTunnel:  {"tcp", "tcpmux", "ws", "wsmux", "wss", "wssmux", "stealth-tcp", "stealth-ws"},
		model.TunnelEngineRakhsh:   {"tcp", "tls", "ws", "wss"},
		model.TunnelEngineDalan:    {"auto", "https"},
	}
	overUDP = map[string][]string{
		model.TunnelEngineBackpack: {"kcp", "quic", "udp", "masque", "awg"},
		model.TunnelEngineCTunnel:  {"game-udp", "game-fec", "game-dup", "game-dtls", "quic-datagram", "udp", "udpmux", "game-kcp", "wg-stealth", "rudp-fec"},
		model.TunnelEngineRakhsh:   {"quic", "quicv2", "kcp", "shabdiz-udp"},
		model.TunnelEngineDNS:      {"both", "master", "vay"},
	}
)

// PortNetwork is "tcp" or "udp", whichever the listening end takes its port on; it is empty for a method that
// makes its own packets, since those share a port with anything.
func PortNetwork(t model.ServerTunnel) string {
	method := t.Transport
	if t.Engine == model.TunnelEngineBackpack && t.Mode == model.TunnelModeDirect {
		method, _ = t.Options["carrier"].(string)
	}
	switch {
	case slices.Contains(overTCP[t.Engine], method):
		return "tcp"
	case slices.Contains(overUDP[t.Engine], method):
		return "udp"
	}
	return ""
}
