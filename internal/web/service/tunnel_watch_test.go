package service

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
)

// exitRelay is the far end of a tunnel: it takes SOCKS connections and, while the exit has internet, opens them.
func exitRelay(t *testing.T, internet *atomic.Bool) int {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	serve := func(c net.Conn) {
		defer c.Close()
		buf := make([]byte, 600)
		read := func(n int) []byte {
			if _, err := io.ReadFull(c, buf[:n]); err != nil {
				return make([]byte, n)
			}
			return buf[:n]
		}
		if methods := read(2)[1]; !strings.Contains(string(read(int(methods))), "\x02") {
			_, _ = c.Write([]byte{5, 0})
		} else {
			_, _ = c.Write([]byte{5, 2})
			read(int(read(2)[1]))
			read(int(read(1)[0]))
			_, _ = c.Write([]byte{1, 0})
		}
		if read(4)[3] != 1 {
			return
		}
		dst := read(6)
		addr := net.TCPAddr{IP: net.IP(append([]byte{}, dst[:4]...)), Port: int(dst[4])<<8 | int(dst[5])}
		_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
		if !internet.Load() {
			return
		}
		site, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", addr.String())
		if err != nil {
			return
		}
		defer site.Close()
		go func() { _, _ = io.Copy(site, c) }()
		_, _ = io.Copy(c, site)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestATunnelIsReportedDownAfterTwoFailedRequestsAndBackAfterOne(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ip=198.51.100.7\nloc=DE\n")
	}))
	defer site.Close()
	urls, watch := realProbeURLs, tunnelWatch
	realProbeURLs, tunnelWatch = []string{site.URL}, tunnel.NewWatch()
	defer func() { realProbeURLs, tunnelWatch = urls, watch }()

	var internet atomic.Bool
	internet.Store(true)
	row := model.ServerTunnel{
		Name: "de1", Engine: model.TunnelEngineBackpack, Role: model.TunnelRolePortal, Enable: true,
		Address: "203.0.113.10", Port: 8443, RelayPort: exitRelay(t, &internet), EngineSecret: "secret",
	}
	if err := database.GetDB().Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	s := &TunnelService{}
	round := func() []TunnelChange {
		t.Helper()
		changes, err := s.CheckTunnels()
		if err != nil {
			t.Fatal(err)
		}
		return changes
	}
	alerted := func() bool {
		t.Helper()
		down, err := s.DownTunnels()
		if err != nil {
			t.Fatal(err)
		}
		return len(down) == 1 && down[0].Tunnel.Name == "de1"
	}

	if changes := round(); len(changes) != 0 || alerted() {
		t.Fatalf("a working tunnel was reported: %+v", changes)
	}
	if last := tunnelWatch.Get(row.Id); !last.OK || last.ExitIP != "198.51.100.7" || last.ExitLoc != "DE" {
		t.Fatalf("check = %+v, want the exit's address and country", last)
	}
	internet.Store(false)
	if changes := round(); len(changes) != 0 || alerted() {
		t.Fatalf("one lost request raised %+v", changes)
	}
	if changes := round(); len(changes) != 1 || changes[0].Up || !alerted() {
		t.Fatalf("two failed requests gave %+v, want the tunnel reported down", changes)
	}
	if changes := round(); len(changes) != 0 {
		t.Fatalf("the same outage was announced again: %+v", changes)
	}
	internet.Store(true)
	if changes := round(); len(changes) != 1 || !changes[0].Up || alerted() {
		t.Fatalf("a working request gave %+v, want the tunnel reported back", changes)
	}

	if err := database.GetDB().Model(&row).Update("enable", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckNow(row.Id); err == nil {
		t.Error("a paused tunnel was tested")
	}
}

func TestATunnelIsNotMadeOnAPortAnotherProgramHolds(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	taken := model.ServerTunnel{Engine: model.TunnelEngineBackpack, Role: model.TunnelRolePortal, Mode: model.TunnelModeReverse, Transport: "tcpmux", Port: port}
	if err := (&TunnelService{}).checkPortsFree(taken, []int{port}); err == nil || !strings.Contains(err.Error(), "TCP port") || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("error = %v, want the busy TCP port named", err)
	}
	taken.Transport = "kcp"
	if tunnel.PortNetwork(taken) == "udp" {
		if err := (&TunnelService{}).checkPortsFree(taken, []int{port}); err != nil {
			t.Errorf("a UDP tunnel was refused for a TCP listener: %v", err)
		}
	}
}
