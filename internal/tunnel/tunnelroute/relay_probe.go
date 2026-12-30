package tunnelroute

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

// RelaySpeaks is what the exit end of a tunnel takes on its relay.
type RelaySpeaks int

const (
	RelaySilent RelaySpeaks = iota
	RelaySocks
	RelayVLESS
)

// ProbeRelay asks the exit end which relay it has. A tunnel that does not answer says nothing about it.
func ProbeRelay(ctx context.Context, t model.ServerTunnel, timeout time.Duration) RelaySpeaks {
	addr, _ := RelayEndpoints(t)
	if speaksVLESS(ctx, t, addr, timeout) {
		return RelayVLESS
	}
	if _, ok := forwarder.RelayRTT(addr, timeout); ok {
		return RelaySocks
	}
	return RelaySilent
}

// speaksVLESS sends one echo to the speed test responder of the exit end, which every exit end runs.
func speaksVLESS(ctx context.Context, t model.ServerTunnel, addr string, timeout time.Duration) bool {
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	user := backpack.RelayUser(t)
	// Version 0, the user, no addons, TCP, then the port and an IPv4 address.
	request := append([]byte{0}, user[:]...)
	request = append(request, 0, 1)
	request = binary.BigEndian.AppendUint16(request, uint16(backpack.ThroughputPort(t.RelayPort)))
	request = append(request, 1, 127, 0, 0, 1)
	if _, err := conn.Write(append(request, speedtest.EchoRequest...)); err != nil {
		return false
	}
	answer := make([]byte, 3) // version, length of the addons, the echo
	_, err = io.ReadFull(conn, answer)
	return err == nil && answer[0] == 0 && answer[1] == 0
}
