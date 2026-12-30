package service

import (
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/linktest"
)

// sharedLinkTest is the one connection-test session of this panel, over the engines its own tunnels run on.
var sharedLinkTest = sync.OnceValue(func() *linktest.Session {
	return linktest.New(
		linktest.Dalan(forwarderEngines[model.TunnelEngineDalan].Binary),
		linktest.BackPack(tunnelEngines.Binary),
		linktest.Rakhsh(rakhshEngines.Binary),
		linktest.CTunnel(forwarderEngines[model.TunnelEngineCTunnel].Binary),
	)
})

func NewLinkTestService() *linktest.Session { return sharedLinkTest() }
