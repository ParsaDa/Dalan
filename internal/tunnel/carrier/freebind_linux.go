package carrier

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// freebind lets a listener take an address this server does not have yet.
func freebind(_, _ string, c syscall.RawConn) error {
	var optErr error
	err := c.Control(func(fd uintptr) {
		optErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_FREEBIND, 1)
	})
	if err != nil {
		return err
	}
	return optErr
}
