//go:build !linux

package carrier

import "syscall"

func freebind(_, _ string, _ syscall.RawConn) error { return nil }
