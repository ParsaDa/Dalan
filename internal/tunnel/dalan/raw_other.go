//go:build !linux

package dalan

import (
	"context"
	"errors"
)

var errRawLinux = errors.New("raw packets need Linux")

// RawProbe says whether this server allows the sockets that raw packets need.
func RawProbe() error { return errRawLinux }

func openRaws(context.Context, string, int, int, int, bool, taker) (wires, error) {
	return nil, errRawLinux
}
