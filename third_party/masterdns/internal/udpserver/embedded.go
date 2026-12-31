package udpserver

import "context"

// RunEmbedded does what Run does besides reading a socket: the caller passes each query to HandlePacket.
func (s *Server) RunEmbedded(ctx context.Context) {
	s.deferredDNSSession.Start(ctx)
	s.deferredConnectSession.Start(ctx)
	s.sessionCleanupLoop(ctx)
}

// HandleQuery is HandlePacket for packets of strangers: a panic costs the packet, not the program.
func (s *Server) HandleQuery(packet []byte) []byte { return s.safeHandlePacket(packet) }
