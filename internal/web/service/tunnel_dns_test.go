package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dnstunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

// fakeCloudflare keeps the records of example.com for the token "good".
type fakeCloudflare struct {
	mu      sync.Mutex
	records []cloudflareRecord
	next    int
}

func newFakeCloudflare(t *testing.T, there ...cloudflareRecord) *fakeCloudflare {
	t.Helper()
	f := &fakeCloudflare{records: there}
	srv := httptest.NewServer(f)
	old := cloudflareAPI
	cloudflareAPI = srv.URL
	t.Cleanup(func() { cloudflareAPI = old; srv.Close() })
	return f
}

func (f *fakeCloudflare) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(code int, result any, message string) {
		w.WriteHeader(code)
		errs := []map[string]any{}
		if message != "" {
			errs = append(errs, map[string]any{"code": 1, "message": message})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": message == "", "result": result, "errors": errs})
	}
	if r.Header.Get("Authorization") != "Bearer good" {
		reply(http.StatusForbidden, nil, "Invalid access token")
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/zones")
	if path == "" {
		reply(http.StatusOK, []CloudflareZone{{ID: "z1", Name: "example.com", Status: "active"}, {ID: "z2", Name: "new.com", Status: "pending"}}, "")
		return
	}
	id := strings.TrimPrefix(strings.TrimPrefix(path, "/z1/dns_records"), "/")
	var rec cloudflareRecord
	_ = json.NewDecoder(r.Body).Decode(&rec)
	at := slices.IndexFunc(f.records, func(old cloudflareRecord) bool { return old.ID == id })
	switch r.Method {
	case http.MethodGet:
		found := []cloudflareRecord{}
		for _, old := range f.records {
			if old.Name == r.URL.Query().Get("name.exact") {
				found = append(found, old)
			}
		}
		reply(http.StatusOK, found, "")
	case http.MethodPost:
		f.next++
		rec.ID = fmt.Sprintf("r%d", f.next)
		f.records = append(f.records, rec)
		reply(http.StatusOK, rec, "")
	case http.MethodPut:
		rec.ID, f.records[at] = id, rec
		reply(http.StatusOK, rec, "")
	case http.MethodDelete:
		f.records = slices.Delete(f.records, at, at+1)
		reply(http.StatusOK, nil, "")
	}
}

func (f *fakeCloudflare) lines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.records {
		line := r.Type + " " + r.Name + " " + r.Content
		if r.Proxied != nil && *r.Proxied {
			line += " proxied"
		}
		out = append(out, line)
	}
	return out
}

// dnsPanel is a panel with a stored token, whose exits really answer DNS on a port of loopback.
func dnsPanel(t *testing.T) (*TunnelService, string) {
	t.Helper()
	svc := newTunnelDB(t)
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	dir := fakeForwarder(t, model.TunnelEngineDNS, true)
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := c.LocalAddr().String()
	c.Close()
	oldResolvers, oldPort, oldPatience, oldPause, oldCheck := dnsPublicResolvers, dnsExitPort, dnsAnswerPatience, dnsAnswerPause, checkDNSPort
	dnsPublicResolvers, dnsAnswerPatience, dnsAnswerPause = []string{addr}, 15*time.Second, 20*time.Millisecond
	checkDNSPort = func() error { return nil }
	t.Cleanup(func() {
		dnsPublicResolvers, dnsExitPort, dnsAnswerPatience, dnsAnswerPause, checkDNSPort = oldResolvers, oldPort, oldPatience, oldPause, oldCheck
	})
	dnsStandIns.health, dnsStandIns.taken = nil, nil
	return svc, startExitAt(t, dir, addr, svc)
}

// startExitAt runs the exit of every DNS tunnel that the panel makes, at addr.
func startExitAt(t *testing.T, dir, addr string, svc *TunnelService) string {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	file := filepath.Join(t.TempDir(), "exit.json")
	write := func() {
		tunnels, _ := svc.GetAll()
		f := dnstunnel.File{Tunnels: map[string]dnstunnel.Config{}}
		for _, tun := range tunnels {
			m, _ := tun.Options["masterDomain"].(string)
			v, _ := tun.Options["vayDomain"].(string)
			f.Tunnels[tun.Name] = dnstunnel.Config{Name: tun.Name, Secret: tun.EngineSecret, MasterDomain: m, VayDomain: v, Relay: "127.0.0.1:1", Listen: addr}
		}
		raw, _ := json.Marshal(f)
		_ = os.WriteFile(file, raw, 0o600)
	}
	write()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = dnstunnel.Serve(ctx, file)
	}()
	go func() {
		for waitContext(ctx, 100*time.Millisecond) {
			write()
		}
	}()
	t.Cleanup(func() { stop(); <-done })
	return dir
}

func runSetup(t *testing.T, svc *TunnelService, req DNSSetupRequest) DNSSetupState {
	t.Helper()
	if err := svc.StartDNSSetup(req); err != nil {
		t.Fatal(err)
	}
	for range 500 {
		if s := svc.DNSSetup(); !s.Running {
			return s
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the setup did not end")
	return DNSSetupState{}
}

func stepsOf(s DNSSetupState) string {
	var out []string
	for _, step := range s.Steps {
		out = append(out, step.ID+":"+step.State)
	}
	return strings.Join(out, " ")
}

func TestCloudflareSetupMakesTheRecordsAndProvesThem(t *testing.T) {
	svc, _ := dnsPanel(t)
	cf := newFakeCloudflare(t, cloudflareRecord{ID: "mail", Type: "MX", Name: "example.com", Content: "mx.example.com"})
	if _, err := svc.SaveCloudflareToken("bad"); err != errCloudflareToken { //nolint:errorlint // the very value is wanted
		t.Fatalf("a refused token gave %v", err)
	}
	if _, err := svc.SaveCloudflareToken("good"); err != nil {
		t.Fatal(err)
	}
	req := DNSSetupRequest{Name: "dns-de", Address: "203.0.113.7", Engine: "both", ZoneId: "z1", Inbounds: []string{"in-443"}}
	got := runSetup(t, svc, req)
	if s := stepsOf(got); s != "token:done exit:done records:done answer:done" {
		t.Fatalf("steps: %s (%+v)", s, got.Steps)
	}
	want := []string{
		"MX example.com mx.example.com", "A n.example.com 203.0.113.7",
		"NS m.example.com n.example.com", "NS v.example.com n.example.com",
	}
	if lines := cf.lines(); !slices.Equal(lines, want) {
		t.Fatalf("records = %q, want %q", lines, want)
	}

	req.Name = "dns-nl"
	req.Address = "203.0.113.8"
	if s := stepsOf(runSetup(t, svc, req)); !strings.HasSuffix(s, "answer:done") {
		t.Fatalf("second tunnel of the domain: %s %+v", s, svc.DNSSetup().Steps)
	}
	if lines := cf.lines(); lines[4] != "A n2.example.com 203.0.113.8" || lines[5] != "NS m2.example.com n2.example.com" {
		t.Fatalf("records of the second tunnel = %q", lines[4:])
	}

	if err := svc.DeleteDNS(got.TunnelId, true, false); err != nil {
		t.Fatal(err)
	}
	if lines := cf.lines(); len(lines) != 4 || lines[0] != want[0] || lines[1] != "A n2.example.com 203.0.113.8" {
		t.Fatalf("after deleting the first tunnel: %q", lines)
	}
}

func TestCloudflareSetupRepairsItsOwnRecordsOnly(t *testing.T) {
	svc, _ := dnsPanel(t)
	cf := newFakeCloudflare(t)
	if _, err := svc.SaveCloudflareToken("good"); err != nil {
		t.Fatal(err)
	}
	first := runSetup(t, svc, DNSSetupRequest{Name: "dns-de", Address: "203.0.113.7", Engine: "both", ZoneId: "z1"})
	on := true
	cf.records[0].Content, cf.records[0].Proxied = "198.51.100.1", &on
	again := DNSSetupRequest{TunnelId: first.TunnelId, ZoneId: "z1"}
	if s := stepsOf(runSetup(t, svc, again)); !strings.HasSuffix(s, "records:done answer:done") {
		t.Fatalf("repair: %s", s)
	}
	if lines := cf.lines(); lines[0] != "A n.example.com 203.0.113.7" || len(lines) != 3 {
		t.Fatalf("records after the repair: %q", lines)
	}

	cf.records[1].Comment = "" // somebody took this one over
	got := runSetup(t, svc, again)
	if s := stepsOf(got); s != "token:done exit:done records:fail answer:wait" || !strings.Contains(got.Steps[2].Detail, "Dalan did not make") {
		t.Fatalf("a foreign record: %s %q", s, got.Steps[2].Detail)
	}
}

func TestStoredCloudflareTokenIsNotReadableInTheDatabase(t *testing.T) {
	svc, _ := dnsPanel(t)
	newFakeCloudflare(t)
	if _, err := svc.SaveCloudflareToken("good"); err != nil {
		t.Fatal(err)
	}
	var row model.Setting
	if err := database.GetDB().Where("key = ?", cloudflareTokenKey).First(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Value == "" || strings.Contains(row.Value, "good") || strings.Contains(row.Value, "Z29vZA") {
		t.Fatalf("stored as %q", row.Value)
	}
	if st := svc.Cloudflare(); st.Error != "" || len(st.Zones) != 2 {
		t.Fatalf("the stored token gave %+v", st)
	}
	if err := svc.ForgetCloudflareToken(); err != nil {
		t.Fatal(err)
	}
	if st := svc.Cloudflare(); st.HasToken {
		t.Fatal("the token is still there")
	}
}

func TestDNSEditStaysOnThisServer(t *testing.T) {
	svc, _ := dnsPanel(t)
	spec := tunnel.PortalSpec{
		Name: "dns-de", Address: "203.0.113.7", Port: 53, Engine: model.TunnelEngineDNS, Transport: "both", Mode: model.TunnelModeDirect,
		Options: map[string]any{forwarder.DNSMasterDomain: "m.example.com", forwarder.DNSVayDomain: "v.example.com"},
	}
	made, err := svc.CreatePortal(spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Node 99 does not exist, so any call to the server abroad would fail the edit.
	if err := database.GetDB().Model(made).Update("node_id", 99).Error; err != nil {
		t.Fatal(err)
	}
	edit := DNSEdit{Engine: "vay", Inbounds: []string{"in-443"}, Settings: model.DNSSettings{
		When: "down", Resolvers: []string{"9.9.9.9", " 9.9.9.9:53"}, Socks: true,
	}}
	got, err := svc.EditDNS(made.Id, edit)
	if err != nil {
		t.Fatal(err)
	}
	if got.Transport != "vay" || !slices.Equal(got.DNS.Resolvers, []string{"9.9.9.9:53"}) || got.DNS.SocksPort < firstSocksPort {
		t.Fatalf("stored %s %+v", got.Transport, got.DNS)
	}
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	edit.Settings.SocksPort = busy.Addr().(*net.TCPAddr).Port
	if _, err := svc.EditDNS(made.Id, edit); err == nil || !strings.Contains(err.Error(), "busy") {
		t.Fatalf("a busy SOCKS port gave %v", err)
	}
}

func TestDNSTakesInboundsOnlyWhileTheirTunnelIsDown(t *testing.T) {
	usual := model.ServerTunnel{Id: 1, Name: "de", Engine: model.TunnelEngineRakhsh, Role: model.TunnelRolePortal, Enable: true, RelayPort: 63001, RouteInbounds: []string{"a"}}
	dns := model.ServerTunnel{
		Id: 2, Name: "dns", Engine: model.TunnelEngineDNS, Role: model.TunnelRolePortal, Enable: true, RelayPort: 63002,
		RouteInbounds: []string{"a", "without a tunnel"}, DNS: &model.DNSSettings{When: model.DNSWhenDown},
	}
	table, start := &dnsStandInTable{}, time.Unix(1_800_000_000, 0)
	for _, step := range []struct {
		at             int
		usualUp, dnsUp bool
		want           string
	}{
		{0, true, true, ""},
		{5, false, true, ""},
		{14, false, true, ""},
		{15, false, true, "a"},
		{20, false, false, "a"}, // nothing better is left, so there is no reason to move
		{30, true, true, "a"},
		{59, true, true, "a"},
		{60, true, true, ""},
		{70, false, false, ""},
		{85, false, false, ""}, // DNS does not work either
		{86, false, true, "a"},
	} {
		table.record([]model.ServerTunnel{usual, dns}, map[int]bool{1: step.usualUp, 2: step.dnsUp}, start.Add(time.Duration(step.at)*time.Second))
		if got := strings.Join(table.of(2), ","); got != step.want {
			t.Fatalf("after %d s DNS carries %q, want %q", step.at, got, step.want)
		}
	}
}
