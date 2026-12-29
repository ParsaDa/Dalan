package dalan

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// unsentLimit keeps data in the session, where another path can take it, instead of in one socket's buffer.
const unsentLimit = 32 << 10

// segment fits a route that carries only 1400 bytes and drops the notice that says so.
const segment = 1340

// tuneSocket asks for BBR, which does not slow down for a few lost packets; a kernel without it keeps its own.
func tuneSocket(_, _ string, c syscall.RawConn) error {
	return c.Control(func(fd uintptr) {
		_ = unix.SetsockoptString(int(fd), unix.IPPROTO_TCP, unix.TCP_CONGESTION, "bbr")
		_ = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_NOTSENT_LOWAT, unsentLimit)
		_ = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_MAXSEG, segment)
	})
}
