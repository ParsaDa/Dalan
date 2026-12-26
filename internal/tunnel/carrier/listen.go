package carrier

import (
	"context"
	"net"
)

// ListenPacket takes a UDP address this server may not have yet, such as that of an interface its tunnel makes.
func ListenPacket(ctx context.Context, addr string) (net.PacketConn, error) {
	return (&net.ListenConfig{Control: freebind}).ListenPacket(ctx, "udp", addr)
}
