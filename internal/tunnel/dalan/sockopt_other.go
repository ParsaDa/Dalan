//go:build !linux

package dalan

import "syscall"

func tuneSocket(_, _ string, _ syscall.RawConn) error { return nil }
