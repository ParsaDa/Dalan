package service

import (
	"path/filepath"
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/linktest"
)

var (
	sharedLinkTest     *linktest.Session
	sharedLinkTestOnce sync.Once
)

// NewLinkTestService returns the one connection-test session of this panel, which runs the ctunnel tool
// installed beside the C-Tunnel engine.
func NewLinkTestService() *linktest.Session {
	sharedLinkTestOnce.Do(func() {
		sharedLinkTest = linktest.New(filepath.Join(config.GetBinFolderPath(), "ctunnel-cli"))
	})
	return sharedLinkTest
}
