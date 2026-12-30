package dnspick

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"

	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func runXray(t *testing.T, binary string, cfg *xray.Config, port int) {
	t.Helper()
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	core := exec.Command(binary, "run", "-c", file)
	core.Stdout, core.Stderr = &out, &out
	if err := core.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = core.Process.Kill()
		_ = core.Wait()
		if t.Failed() {
			t.Logf("config %s\n%s", raw, out.String())
		}
	})
	for range 100 {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("xray did not start")
}

// "localhost" stands for a blocked site here: the server's own DNS knows it, so it opens if anything leaks to it.
func TestRealCoreUsesTheChosenDNSAndNeverOpensWhatItBlocks(t *testing.T) {
	binary := os.Getenv("XRAY_E2E_BINARY")
	if binary == "" {
		t.Skip("set XRAY_E2E_BINARY to run against a real Xray")
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "site") }))
	defer site.Close()
	_, sitePort, _ := net.SplitHostPort(site.Listener.Addr().String())
	main := resolver(t, map[string]string{"site.example": "127.0.0.1", "zero.example": "0.0.0.0", "localhost.": "nx", "localhost": "nx"})
	backup := resolver(t, map[string]string{"site.example": "127.0.0.1", "spare.example": "127.0.0.1", "zero.example": "0.0.0.0", "localhost": "nx"})

	socks, door := freePort(t), freePort(t)
	settings, _ := json.Marshal(map[string]any{"address": "8.8.8.8", "port": 53, "network": "udp,tcp"})
	cfg := &xray.Config{
		InboundConfigs: []xray.InboundConfig{
			{Listen: json_util.RawMessage(`"127.0.0.1"`), Port: socks, Protocol: "socks", Settings: json_util.RawMessage(`{"udp":true}`), Tag: "users"},
			{Listen: json_util.RawMessage(`"127.0.0.1"`), Port: door, Protocol: "dokodemo-door", Settings: settings, Tag: "phone"},
		},
		OutboundConfigs: json_util.RawMessage(`[{"tag":"direct","protocol":"freedom","settings":{"finalRules":[{"action":"allow"}]}}]`),
	}
	if err := Apply(cfg, Choice{Main: main, Backup: backup, Answer: true}); err != nil {
		t.Fatal(err)
	}
	runXray(t, binary, cfg, socks)

	proxy, _ := url.Parse(fmt.Sprintf("socks5h://127.0.0.1:%d", socks))
	users := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}}
	open := func(host string) (string, time.Duration) {
		started := time.Now()
		resp, err := users.Get("http://" + net.JoinHostPort(host, sitePort))
		if err != nil {
			return "", time.Since(started)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return string(body), time.Since(started)
	}
	if got, _ := open("site.example"); got != "site" {
		t.Errorf("a name only the chosen DNS knows did not open: %q", got)
	}
	if got, _ := open("spare.example"); got != "site" {
		t.Errorf("the backup was not asked when the main DNS stayed silent: %q", got)
	}
	for _, blocked := range []string{"zero.example", "localhost"} {
		if got, took := open(blocked); got != "" || took > 5*time.Second {
			t.Errorf("%s, which the chosen DNS blocks: got %q after %s, want a quick refusal", blocked, got, took)
		}
	}

	for _, network := range []string{"udp", "tcp"} {
		client := &dns.Client{Net: network, Timeout: 5 * time.Second}
		answer, _, err := client.Exchange(new(dns.Msg).SetQuestion("site.example.", dns.TypeA), fmt.Sprintf("127.0.0.1:%d", door))
		if err != nil || len(answer.Answer) != 1 || answer.Answer[0].(*dns.A).A.String() != "127.0.0.1" {
			t.Errorf("a phone that asks 8.8.8.8 over %s got %v (%v), want the chosen DNS's answer", network, answer, err)
		}
	}
}
