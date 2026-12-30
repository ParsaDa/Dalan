package main

import (
	"context"
	"crypto/subtle"
	"encoding/binary"
	"io"
	"net"
	"syscall"
	"time"
)

const (
	opEcho     = 'E'
	opDownload = 'D'
	opUpload   = 'U'

	secretLen = 16
	chunk     = 64 << 10
	openWait  = 5 * time.Second
)

// serve answers the measurements at the abroad end. It asks for the secret, since no-tunnel reaches it from outside.
func serve(ln net.Listener, secret string) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go answer(c, secret)
	}
}

func answer(c net.Conn, secret string) {
	defer c.Close()
	h := make([]byte, secretLen+5)
	_ = c.SetDeadline(time.Now().Add(openWait))
	if _, err := io.ReadFull(c, h); err != nil || subtle.ConstantTimeCompare(h[:secretLen], []byte(secret[:secretLen])) != 1 {
		return
	}
	length := min(time.Duration(binary.BigEndian.Uint32(h[secretLen+1:]))*time.Millisecond, time.Minute)
	_ = c.SetDeadline(time.Now().Add(length))
	buf := make([]byte, chunk)
	switch h[secretLen] {
	case opEcho:
		_, _ = io.Copy(c, c)
	case opDownload:
		for i := range buf {
			buf[i] = byte(i*7 + i>>8)
		}
		for {
			if _, err := c.Write(buf); err != nil {
				return
			}
		}
	case opUpload:
		// Every chunk is confirmed, so the sender counts what arrived and not what sits in buffers.
		for {
			if _, err := io.ReadFull(c, buf); err != nil {
				return
			}
			if _, err := c.Write([]byte{1}); err != nil {
				return
			}
		}
	}
}

// caller opens measuring connections through the tunnel, or straight to the other server.
type caller struct {
	addr, secret string
	control      func(network, address string, c syscall.RawConn) error
}

func (l caller) open(op byte, length time.Duration) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(context.Background(), openWait)
	defer cancel()
	c, err := (&net.Dialer{Control: l.control}).DialContext(ctx, "tcp", l.addr)
	if err != nil {
		return nil, err
	}
	h := make([]byte, secretLen+5)
	copy(h, l.secret[:secretLen])
	h[secretLen] = op
	binary.BigEndian.PutUint32(h[secretLen+1:], uint32(length.Milliseconds()))
	_ = c.SetDeadline(time.Now().Add(openWait))
	if _, err := c.Write(h); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func echo(c net.Conn, wait time.Duration) (time.Duration, error) {
	b := make([]byte, 64)
	start := time.Now()
	_ = c.SetDeadline(start.Add(wait))
	if _, err := c.Write(b); err != nil {
		return 0, err
	}
	_, err := io.ReadFull(c, b)
	return time.Since(start), err
}

// fresh is one new user connection: open it, get one answer, close it.
func (l caller) fresh() error {
	c, err := l.open(opEcho, 2*openWait)
	if err != nil {
		return err
	}
	defer c.Close()
	_, err = echo(c, openWait)
	return err
}
