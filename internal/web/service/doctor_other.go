//go:build !linux

package service

import "errors"

func openPacketSocket() error { return errors.New("raw packet sockets need Linux") }
