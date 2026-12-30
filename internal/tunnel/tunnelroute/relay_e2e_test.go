package tunnelroute

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func freePort(t *testing.T, network string) int {
	t.Helper()
	if network == "udp" {
		c, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.LocalAddr().(*net.UDPAddr).Port
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func udpEcho(t *testing.T) int {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	go func() {
		b := make([]byte, 2048)
		for {
			n, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			_, _ = c.WriteTo(append([]byte("echo "), b[:n]...), from)
		}
	}()
	return c.LocalAddr().(*net.UDPAddr).Port
}

func askUDP(t *testing.T, port int, what string) (string, error) {
	t.Helper()
	c, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(1500 * time.Millisecond))
	if _, err := c.Write([]byte(what)); err != nil {
		return "", err
	}
	b := make([]byte, 2048)
	n, err := c.Read(b)
	return string(b[:n]), err
}

// The engine is left out: it carries one loopback port to another, so both cores meet on the relay port.
func TestRealCoresCarryTheUsersUDPOnceTheExitSpeaksVLESS(t *testing.T) {
	binary := os.Getenv("XRAY_E2E_BINARY")
	if binary == "" {
		t.Skip("set XRAY_E2E_BINARY to run against a real Xray")
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "site") }))
	defer site.Close()
	echoPort := udpEcho(t)

	for _, old := range []bool{false, true} {
		t.Run(fmt.Sprintf("exit older than 0.9.0: %v", old), func(t *testing.T) {
			end := backpackEnd(model.TunnelRoleBridge)
			end.RelayPort = freePort(t, "tcp")
			var responders speedtest.Responders
			if err := responders.Sync([]string{fmt.Sprintf("127.0.0.1:%d", backpack.ThroughputPort(end.RelayPort))}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = responders.Sync(nil) })

			outbounds := json_util.RawMessage(`[{"tag":"direct","protocol":"freedom","settings":{"finalRules":[{"action":"allow"}]}}]`)
			exit := &xray.Config{OutboundConfigs: outbounds}
			if err := Apply(exit, []model.ServerTunnel{end}); err != nil {
				t.Fatal(err)
			}
			if old {
				door := exit.InboundConfigs[1]
				door.Listen, door.Port = json_util.RawMessage(`"127.0.0.1"`), end.RelayPort
				exit.InboundConfigs = []xray.InboundConfig{door}
			}
			runCore(t, binary, exit)

			entry := end
			entry.Role = model.TunnelRolePortal
			entry.RouteInbounds = []string{"user-tcp", "user-udp"}
			want := RelayVLESS
			if old {
				want = RelaySocks
			}
			got := RelaySilent
			for end := time.Now().Add(10 * time.Second); got == RelaySilent && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
				got = ProbeRelay(t.Context(), entry, time.Second)
			}
			if got != want {
				t.Fatalf("the relay speaks %v, want %v", got, want)
			}

			// An entry end that has not asked yet, or is older itself, keeps working over SOCKS.
			for _, udp := range []bool{false, !old} {
				entry.RelayUDP = udp
				tcpDoor, udpDoor := freePort(t, "tcp"), freePort(t, "udp")
				door := func(tag, network string, port int, target int) xray.InboundConfig {
					settings, _ := json.Marshal(map[string]any{"address": "127.0.0.1", "port": target, "network": network})
					return xray.InboundConfig{Listen: json_util.RawMessage(`"127.0.0.1"`), Port: port, Protocol: "dokodemo-door", Settings: settings, Tag: tag}
				}
				var sitePort int
				_, _ = fmt.Sscanf(site.URL[strings.LastIndex(site.URL, ":")+1:], "%d", &sitePort)
				users := &xray.Config{OutboundConfigs: outbounds, InboundConfigs: []xray.InboundConfig{
					door("user-tcp", "tcp", tcpDoor, sitePort), door("user-udp", "udp", udpDoor, echoPort),
				}}
				if err := Apply(users, []model.ServerTunnel{entry}); err != nil {
					t.Fatal(err)
				}
				runCore(t, binary, users)

				var body string
				for end := time.Now().Add(10 * time.Second); body == "" && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
					if resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", tcpDoor)); err == nil {
						raw, _ := io.ReadAll(resp.Body)
						_ = resp.Body.Close()
						body = string(raw)
					}
				}
				if body != "site" {
					t.Fatalf("relayUdp=%v: the site answered %q through the tunnel", udp, body)
				}
				reply, err := askUDP(t, udpDoor, "shot")
				if udp && (err != nil || reply != "echo shot") {
					t.Fatalf("UDP through the tunnel: %q, %v", reply, err)
				}
				if !udp && err == nil {
					t.Fatalf("SOCKS carried UDP (%q): the entry would not have to ask the exit", reply)
				}
			}
		})
	}
}
