package service

import (
	"context"
	"io"
	"net"
	"sync/atomic"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
)

const (
	exitSilent int32 = iota
	exitOld
	exitNew
)

// relayOf answers the way the relay of an exit end does: an old one knows SOCKS only and hangs up on the rest.
func relayOf(t *testing.T, user []byte, kind *atomic.Int32) int {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				first := make([]byte, 1)
				if _, err := io.ReadFull(c, first); err != nil || kind.Load() == exitSilent {
					return
				}
				if first[0] == 5 {
					_, _ = c.Write([]byte{5, 2})
					return
				}
				rest := make([]byte, 16+2+2+5+2)
				if _, err := io.ReadFull(c, rest); err != nil || kind.Load() != exitNew || string(rest[:16]) != string(user) {
					return
				}
				_, _ = c.Write([]byte{0, 0, 0})
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestATunnelFollowsWhatItsExitServerCanCarry(t *testing.T) {
	svc := newTunnelDB(t)
	row := model.ServerTunnel{
		Name: "de1", Engine: model.TunnelEngineBackpack, Role: model.TunnelRolePortal, Enable: true,
		Address: "203.0.113.10", Port: 8443, UUID: "8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10",
	}
	user := backpack.RelayUser(row)
	var kind atomic.Int32
	row.RelayPort = relayOf(t, user[:], &kind)
	if err := database.GetDB().Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	for i, step := range []struct {
		exit int32
		udp  bool
	}{
		{exitOld, false},
		{exitNew, true}, // the exit server was updated
		{exitSilent, true},
		{exitOld, true},
		{exitOld, true},
		{exitNew, true}, // two bad probes were a hiccup, and the count starts again
		{exitOld, true},
		{exitOld, true},
		{exitOld, false}, // it runs an older Dalan again
	} {
		kind.Store(step.exit)
		now, err := svc.get(row.Id)
		if err != nil {
			t.Fatal(err)
		}
		svc.followRelay(*now)
		if now, err = svc.get(row.Id); err != nil || now.RelayUDP != step.udp {
			t.Fatalf("step %d: relayUdp = %v, want %v (%v)", i, now.RelayUDP, step.udp, err)
		}
	}
}
