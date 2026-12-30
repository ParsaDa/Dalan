//go:build !linux

package dalan

import (
	"net"
	"syscall"
)

func tuneSocket(_, _ string, _ syscall.RawConn) error { return nil }

func deepen(c *net.IPConn, size int) {
	_ = c.SetReadBuffer(size)
	_ = c.SetWriteBuffer(size)
}
