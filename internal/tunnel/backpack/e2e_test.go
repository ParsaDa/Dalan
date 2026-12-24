package backpack

import (
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func reservePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func greetingServer(t *testing.T) net.Addr {
	t.Helper()
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("backend: %v", err)
	}
	t.Cleanup(func() { backend.Close() })
	go func() {
		for {
			conn, err := backend.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				_, _ = io.WriteString(conn, "from the bridge side\n")
			}()
		}
	}()
	return backend.Addr()
}

// Needs the real engine: DALAN_BACKPACK_E2E_BINARY=/path/to/backpack go test ./internal/tunnel/backpack/
func TestARealEngineCarriesAForwardedPortFromThePortalToTheBridge(t *testing.T) {
	binary := os.Getenv("DALAN_BACKPACK_E2E_BINARY")
	if binary == "" {
		t.Skip("DALAN_BACKPACK_E2E_BINARY is not set")
	}
	backend := greetingServer(t)
	cases := []struct {
		transport string
		options   map[string]any
	}{
		{"tcp", nil},
		{"tcp", map[string]any{"encryption": "scrap"}},
		{"tcpmux", nil},
		{"stealth", nil},
		{"ws", nil},
		{"wss", nil},
		{"wsmux", nil},
		{"wssmux", nil},
		{"kcp", nil},
		{"kcp", map[string]any{"kcp_datashards": 10, "kcp_parityshards": 3}},
		{"quic", nil},
		{"sudoku", nil},
		{"ledger", nil},
		{"tide", nil},
		{"chameleon", nil},
		{methodVision, nil},
		{methodXHTTP, nil},
		{methodNative, nil},
	}
	for i, tc := range cases {
		t.Run(fmt.Sprintf("%s %v", tc.transport, tc.options), func(t *testing.T) {
			tunnelPort, userPort := reservePort(t), reservePort(t)
			portalEnd := model.ServerTunnel{
				Name: "e2e", Role: model.TunnelRolePortal, Engine: model.TunnelEngineBackpack, Enable: true,
				Address: "127.0.0.1", Port: tunnelPort, Transport: tc.transport, Options: tc.options,
				UUID:         fmt.Sprintf("8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e%02d", i),
				ForwardPorts: []string{fmt.Sprintf("%d=%s", userPort, backend)},
			}
			bridgeEnd := portalEnd
			bridgeEnd.Role, bridgeEnd.ForwardPorts = model.TunnelRoleBridge, nil

			for _, end := range []model.ServerTunnel{portalEnd, bridgeEnd} {
				if tool := helperTool(end); tool != "" && HelperInstaller.Ensure(end) != nil {
					if err := HelperInstaller.Install(t.Context(), tool, runtime.GOARCH); err != nil {
						t.Fatalf("install %s: %v", tool, err)
					}
				}
			}
			portal, bridge := NewSupervisor(binary, t.TempDir()), NewSupervisor(binary, t.TempDir())
			t.Cleanup(portal.StopAll)
			t.Cleanup(bridge.StopAll)
			if err := portal.Reconcile([]model.ServerTunnel{portalEnd}); err != nil {
				t.Fatalf("portal Reconcile: %v", err)
			}
			if err := bridge.Reconcile([]model.ServerTunnel{bridgeEnd}); err != nil {
				t.Fatalf("bridge Reconcile: %v", err)
			}
			expectGreeting(t, fmt.Sprintf("127.0.0.1:%d", userPort))
		})
	}
}

func expectGreeting(t *testing.T, addr string) {
	t.Helper()
	var lastErr error
	for deadline := time.Now().Add(45 * time.Second); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			lastErr = err
			continue
		}
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		buf := make([]byte, 64)
		n, err := conn.Read(buf)
		conn.Close()
		if err != nil {
			lastErr = err
			continue
		}
		if got := string(buf[:n]); got != "from the bridge side\n" {
			t.Fatalf("read %q through the forwarded port, want the backend's greeting", got)
		}
		return
	}
	t.Fatalf("nothing came through the forwarded port within 45s: %v", lastErr)
}
