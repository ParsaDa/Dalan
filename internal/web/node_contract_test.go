package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/miekg/dns"
	"github.com/robfig/cron/v3"
	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/cdnscan"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/dnspick"
	"github.com/mhsanaei/3x-ui/v3/internal/files"
	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
	"github.com/mhsanaei/3x-ui/v3/internal/sitecheck"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
	"github.com/mhsanaei/3x-ui/v3/internal/testpg"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/util/crypto"
	"github.com/mhsanaei/3x-ui/v3/internal/util/wirecodec"
	"github.com/mhsanaei/3x-ui/v3/internal/web/global"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// nodeUnderContract serves the production router as a node and records every
// request the node refused for auth or scope.
type nodeUnderContract struct {
	srv           *httptest.Server
	stripProtobuf atomic.Bool
	mu            sync.Mutex
	refused       []string
}

func startContractNode(t *testing.T) *nodeUnderContract {
	t.Helper()
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "x-ui.db"))
	prevMgr := runtime.GetManager()
	runtime.SetManager(runtime.NewManager(runtime.LocalDeps{APIPort: func() int { return 0 }, SetNeedRestart: func() {}}))
	t.Cleanup(func() { runtime.SetManager(prevMgr) })

	previous := global.GetWebServer()
	s := NewServer(nil)
	s.cron = cron.New(cron.WithLocation(time.Local), cron.WithSeconds())
	global.SetWebServer(s)
	t.Cleanup(func() {
		s.cancel()
		global.SetWebServer(previous)
	})
	engine, err := s.initRouter()
	if err != nil {
		t.Fatalf("initRouter: %v", err)
	}
	n := &nodeUnderContract{}
	n.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK, stripProtobuf: n.stripProtobuf.Load()}
		engine.ServeHTTP(rec, r)
		if rec.status == http.StatusUnauthorized || rec.status == http.StatusForbidden {
			n.mu.Lock()
			n.refused = append(n.refused, r.Method+" "+r.URL.Path+" -> "+strconv.Itoa(rec.status))
			n.mu.Unlock()
		}
	}))
	t.Cleanup(n.srv.Close)
	return n
}

type statusRecorder struct {
	http.ResponseWriter
	status        int
	stripProtobuf bool
	wroteHeader   bool
}

func (r *statusRecorder) stripCapsHeader() {
	if !r.stripProtobuf {
		return
	}
	if caps := r.Header().Get(wirecodec.CapsHeader); caps != "" {
		var kept []string
		for _, c := range strings.Split(caps, ",") {
			if strings.TrimSpace(c) != wirecodec.CapProtobuf {
				kept = append(kept, c)
			}
		}
		r.Header().Set(wirecodec.CapsHeader, strings.Join(kept, ","))
	}
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.wroteHeader {
		r.wroteHeader = true
		r.stripCapsHeader()
	}
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.wroteHeader = true
		r.stripCapsHeader()
	}
	return r.ResponseWriter.Write(p)
}

func (n *nodeUnderContract) takeRefused() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := n.refused
	n.refused = nil
	return out
}

func (n *nodeUnderContract) masterWithToken(t *testing.T, scope string) *runtime.Remote {
	t.Helper()
	token := "contract-" + scope
	if err := database.GetDB().Create(&model.ApiToken{
		Name: "master-" + scope, Token: crypto.HashTokenSHA256(token), Enabled: true, Scope: scope,
	}).Error; err != nil {
		t.Fatalf("seed %s token: %v", scope, err)
	}
	u, _ := url.Parse(n.srv.URL)
	port, _ := strconv.Atoi(u.Port())
	return runtime.NewRemote(&model.Node{
		Id: 1, Name: "contract-node", Scheme: "http", Address: u.Hostname(), Port: port,
		BasePath: "/", ApiToken: token, Enable: true, AllowPrivateAddress: true,
	}, nil)
}

func nodeRow(t *testing.T, tag string) (*model.Inbound, bool) {
	t.Helper()
	var ib model.Inbound
	err := database.GetDB().Where("tag = ?", tag).First(&ib).Error
	return &ib, err == nil
}

func nodeTraffic(t *testing.T, email string) int64 {
	t.Helper()
	var ct xray.ClientTraffic
	if err := database.GetDB().Where("email = ?", email).First(&ct).Error; err != nil {
		t.Fatalf("client_traffics %s: %v", email, err)
	}
	return ct.Up + ct.Down
}

func seedNodeTraffic(t *testing.T, emails ...string) {
	t.Helper()
	for _, e := range emails {
		if err := database.GetDB().Model(&xray.ClientTraffic{}).Where("email = ?", e).
			Updates(map[string]any{"up": 100, "down": 200}).Error; err != nil {
			t.Fatalf("seed traffic %s: %v", e, err)
		}
	}
	if err := database.GetDB().Model(&model.Inbound{}).Where("tag = ?", contractTag).
		Updates(map[string]any{"up": 100, "down": 200}).Error; err != nil {
		t.Fatalf("seed inbound traffic: %v", err)
	}
}

const contractTag = "in-51001-tcp"

func TestRemoteInboundCatalogScopeAndProjection(t *testing.T) {
	cleanup, err := testpg.IsolatePackage("inbound_catalog")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cleanup)
	node := startContractNode(t)
	db := database.GetDB()
	var user model.User
	if err := db.Order("id ASC").First(&user).Error; err != nil {
		t.Fatal(err)
	}
	owned := masterInbound("owned", true, "private")
	owned.UserId, owned.Listen = user.Id, "127.0.0.1"
	other := masterInbound("different owner", true, "private-other")
	other.UserId, other.Port, other.Tag = user.Id+1, 51002, "in-51002-tcp"
	if err := db.Create([]*model.Inbound{owned, other}).Error; err != nil {
		t.Fatal(err)
	}
	var reads, wide atomic.Int32
	if err := db.Callback().Query().After("gorm:query").Register("test:catalog_projection", func(tx *gorm.DB) {
		if tx.Statement.Table == "inbounds" {
			reads.Add(1)
			sql := tx.Statement.SQL.String()
			if strings.Contains(sql, "*") || strings.Contains(sql, "settings") {
				wide.Add(1)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{model.ApiScopeAdmin, model.ApiScopeNodeAdmin, model.ApiScopeNodeSync, model.ApiScopeMonitor} {
		t.Run(scope, func(t *testing.T) {
			node.masterWithToken(t, scope)
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, node.srv.URL+"/panel/api/inbounds/catalog", nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer contract-"+scope)
			resp, err := node.srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if scope == model.ApiScopeMonitor {
				if resp.StatusCode != http.StatusForbidden {
					t.Fatalf("monitor catalog status=%d, want forbidden", resp.StatusCode)
				}
				return
			}
			var envelope struct {
				Success bool
				Obj     []map[string]any
			}
			if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
				t.Fatal(err)
			}
			if resp.StatusCode != http.StatusOK || !envelope.Success || len(envelope.Obj) != 1 {
				t.Fatalf("catalog status=%d envelope=%+v", resp.StatusCode, envelope)
			}
			got := envelope.Obj[0]
			if len(got) != 6 || got["id"] != float64(owned.Id) || got["tag"] != owned.Tag ||
				got["remark"] != owned.Remark || got["listen"] != owned.Listen ||
				got["protocol"] != string(owned.Protocol) || got["port"] != float64(owned.Port) {
				t.Fatalf("unexpected catalog fields: %v", got)
			}
		})
	}
	if reads.Load() != 3 || wide.Load() != 0 {
		t.Fatalf("catalog queries = %d, wide queries = %d", reads.Load(), wide.Load())
	}
}

func masterInbound(remark string, enable bool, clients ...string) *model.Inbound {
	entries := make([]string, 0, len(clients))
	for i, email := range clients {
		entries = append(entries, `{"email":"`+email+`","enable":true,"subId":"s-`+email+
			`","id":"0b6d5c2e-7c1a-4f4e-9d3b-00000000000`+strconv.Itoa(i)+`"}`)
	}
	return &model.Inbound{
		Tag: contractTag, Remark: remark, Enable: enable, Port: 51001, Protocol: model.VLESS,
		Settings:       `{"clients":[` + strings.Join(entries, ",") + `],"decryption":"none"}`,
		StreamSettings: `{"network":"tcp","security":"none","tcpSettings":{"header":{"type":"none"}}}`,
		Sniffing:       `{}`,
	}
}

func nodeEmails(t *testing.T) []string {
	t.Helper()
	ib, ok := nodeRow(t, contractTag)
	if !ok {
		t.Fatal("node has no contract inbound")
	}
	clients, err := (&service.InboundService{}).GetClients(ib)
	if err != nil {
		t.Fatalf("parse node clients: %v", err)
	}
	emails := make([]string, 0, len(clients))
	for _, c := range clients {
		emails = append(emails, c.Email)
	}
	return emails
}

// TestMasterNodeContract sends every node call the master makes through the production
// router, once per enrollment scope; UpdatePanel is excluded from node-sync on purpose.
func TestMasterNodeContract(t *testing.T) {
	for _, tc := range []struct {
		name          string
		scope         string
		stripProtobuf bool
	}{
		{name: model.ApiScopeAdmin, scope: model.ApiScopeAdmin},
		{name: model.ApiScopeNodeSync, scope: model.ApiScopeNodeSync},
		{name: model.ApiScopeNodeSync + "_legacy_json", scope: model.ApiScopeNodeSync, stripProtobuf: true},
	} {
		scope := tc.scope
		t.Run(tc.name, func(t *testing.T) {
			// A temporary SQLite path is already isolated. PostgreSQL needs a
			// separate schema per scope, including move receipts and API tokens.
			cleanup, err := testpg.IsolatePackage("node_contract_" + tc.name)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(cleanup)
			node := startContractNode(t)
			node.stripProtobuf.Store(tc.stripProtobuf)
			master := node.masterWithToken(t, scope)
			ctx := context.Background()
			restarts := make(chan struct{}, 1)
			global.SetRestartHook(func() { restarts <- struct{}{} })
			t.Cleanup(func() { global.SetRestartHook(func() {}) })

			cells := []struct {
				name   string
				covers []string
				run    func() error
				check  func(t *testing.T)
			}{
				{"CheckPreserveClientTraffic reads the node's reset capability", []string{"CheckPreserveClientTraffic"}, func() error {
					return master.CheckPreserveClientTraffic(ctx)
				}, nil},
				{"CheckWireguardDevices reads the node's device capability", []string{"CheckWireguardDevices"}, func() error {
					return master.CheckWireguardDevices(ctx)
				}, nil},
				{"AddInbound creates the inbound with its clients", []string{"AddInbound"}, func() error {
					return master.AddInbound(ctx, masterInbound("added", true, "c0", "c1"))
				}, func(t *testing.T) {
					if got := nodeEmails(t); strings.Join(got, ",") != "c0,c1" {
						t.Fatalf("node clients = %v, want c0,c1", got)
					}
				}},
				{"UpdateInbound applies remark, clients and enable", []string{"UpdateInbound", "AddUser", "RemoveUser", "ReconcileInbound"}, func() error {
					ib := masterInbound("updated", false, "c0", "c1", "c2")
					if err := master.AddUser(ctx, ib, nil); err != nil {
						return err
					}
					if err := master.RemoveUser(ctx, ib, ""); err != nil {
						return err
					}
					if _, err := master.ReconcileInbound(ctx, ib, true); err != nil {
						return err
					}
					return master.UpdateInbound(ctx, ib, ib)
				}, func(t *testing.T) {
					ib, _ := nodeRow(t, contractTag)
					if ib.Remark != "updated" || ib.Enable {
						t.Fatalf("node remark=%q enable=%v, want updated/false", ib.Remark, ib.Enable)
					}
					if got := nodeEmails(t); strings.Join(got, ",") != "c0,c1,c2" {
						t.Fatalf("node clients = %v, want c0,c1,c2", got)
					}
				}},
				{"SetInboundSubSortIndex reaches the node", []string{"SetInboundSubSortIndex"}, func() error {
					return master.SetInboundSubSortIndex(ctx, masterInbound("updated", false), 7)
				}, func(t *testing.T) {
					if ib, _ := nodeRow(t, contractTag); ib.SubSortIndex != 7 {
						t.Fatalf("node subSortIndex = %d, want 7", ib.SubSortIndex)
					}
				}},
				{"Guarded remark preserves clients and enable", []string{"SupportsScopedInboundRemark", "ReconcileInboundRemark"}, func() error {
					supported, err := master.SupportsScopedInboundRemark(ctx)
					if err != nil {
						return fmt.Errorf("check scoped remark capability: %w", err)
					}
					if !supported {
						return fmt.Errorf("receiver did not advertise scoped remarks")
					}
					ib, ok := nodeRow(t, contractTag)
					if !ok {
						return fmt.Errorf("inbound %q is missing", contractTag)
					}
					target := runtime.RemoteInboundOption{Id: ib.Id, Tag: ib.Tag}
					return master.ReconcileInboundRemark(ctx, target, "guarded", []string{"unrelated-pending@example.test"})
				}, func(t *testing.T) {
					ib, _ := nodeRow(t, contractTag)
					if ib.Remark != "guarded" || ib.Enable {
						t.Fatalf("node remark=%q enable=%v, want guarded/false", ib.Remark, ib.Enable)
					}
					if got := nodeEmails(t); strings.Join(got, ",") != "c0,c1,c2" {
						t.Fatalf("node clients = %v, want c0,c1,c2", got)
					}
				}},
				{"AddClient attaches one client", []string{"AddClient"}, func() error {
					_, err := master.AddClient(ctx, masterInbound("updated", false), model.Client{
						Email: "c3", ID: "0b6d5c2e-7c1a-4f4e-9d3b-000000000003", SubID: "s-c3", Enable: true,
					})
					return err
				}, func(t *testing.T) {
					if got := nodeEmails(t); !strings.Contains(strings.Join(got, ","), "c3") {
						t.Fatalf("node clients = %v, want c3 among them", got)
					}
				}},
				{"AddClientGroup attaches one client to two inbounds", []string{"AddClientGroup"}, func() error {
					second := masterInbound("grouped", false)
					second.Tag, second.Port = "in-51002-tcp", 51002
					if err := master.AddInbound(ctx, second); err != nil {
						return err
					}
					client, err := json.Marshal(model.Client{
						Email: "grouped", ID: "0b6d5c2e-7c1a-4f4e-9d3b-000000000004", SubID: "s-grouped", Enable: true,
					})
					if err != nil {
						return err
					}
					_, ack, err := master.AddClientGroup(ctx, []string{contractTag, second.Tag}, client)
					if err == nil && !slices.Equal(ack, []bool{true, true}) {
						return fmt.Errorf("acknowledged inbounds %v, want both", ack)
					}
					return err
				}, func(t *testing.T) {
					for _, tag := range []string{contractTag, "in-51002-tcp"} {
						inbound, ok := nodeRow(t, tag)
						if !ok {
							t.Fatalf("node has no inbound %s", tag)
						}
						clients, err := (&service.InboundService{}).GetClients(inbound)
						if err != nil || !slices.ContainsFunc(clients, func(c model.Client) bool { return c.Email == "grouped" }) {
							t.Fatalf("node inbound %s received no grouped client, err=%v", tag, err)
						}
					}
				}},
				{"UpdateUser changes the client's limits", []string{"UpdateUser"}, func() error {
					_, err := master.UpdateUser(ctx, masterInbound("updated", false), "c3", model.Client{
						Email: "c3", ID: "0b6d5c2e-7c1a-4f4e-9d3b-000000000003", SubID: "s-c3", Enable: true, TotalGB: 5 << 30,
					})
					return err
				}, func(t *testing.T) {
					var ct xray.ClientTraffic
					database.GetDB().Where("email = ?", "c3").First(&ct)
					if ct.Total != 5<<30 {
						t.Fatalf("node c3 total = %d, want %d", ct.Total, int64(5<<30))
					}
				}},
				{"ResetClientTraffic zeroes one client", []string{"ResetClientTraffic"}, func() error {
					seedNodeTraffic(t, "c0")
					return master.ResetClientTraffic(ctx, nil, "c0")
				}, func(t *testing.T) {
					if u := nodeTraffic(t, "c0"); u != 0 {
						t.Fatalf("node c0 usage = %d, want 0", u)
					}
				}},
				{"ResetClientTraffics zeroes several clients", []string{"ResetClientTraffics"}, func() error {
					seedNodeTraffic(t, "c1", "c2")
					return master.ResetClientTraffics(ctx, []string{"c1", "c2"})
				}, func(t *testing.T) {
					if u := nodeTraffic(t, "c1") + nodeTraffic(t, "c2"); u != 0 {
						t.Fatalf("node c1+c2 usage = %d, want 0", u)
					}
				}},
				{"ResetInboundTraffic zeroes the inbound", []string{"ResetInboundTraffic"}, func() error {
					seedNodeTraffic(t)
					return master.ResetInboundTraffic(ctx, masterInbound("updated", false))
				}, func(t *testing.T) {
					if ib, _ := nodeRow(t, contractTag); ib.Up+ib.Down != 0 {
						t.Fatalf("node inbound usage = %d, want 0", ib.Up+ib.Down)
					}
				}},
				{"ResetAllTraffics zeroes every inbound's counters", []string{"ResetAllTraffics"}, func() error {
					seedNodeTraffic(t)
					return master.ResetAllTraffics(ctx)
				}, func(t *testing.T) {
					if ib, _ := nodeRow(t, contractTag); ib.Up+ib.Down != 0 {
						t.Fatalf("node inbound usage = %d, want 0", ib.Up+ib.Down)
					}
				}},
				{"FetchTrafficSnapshot reads every part of the snapshot", []string{"FetchTrafficSnapshot"}, func() error {
					for i := range 3 {
						snapshot, err := master.FetchTrafficSnapshot(ctx)
						if err != nil {
							return err
						}
						if i > 0 && snapshot.StructuralRevision == "" {
							return fmt.Errorf("node did not negotiate compact snapshots")
						}
					}
					return nil
				}, nil},
				{"PushGlobalClientTraffics is accepted", []string{"PushGlobalClientTraffics"}, func() error {
					return master.PushGlobalClientTraffics(ctx, "master-guid", []*xray.ClientTraffic{{Email: "c0", Up: 1, Down: 2}})
				}, nil},
				{"PushRoutingRules reaches the node's own checks only with node-admin authority", []string{"PushRoutingRules", "SupportsMasterRouting"}, func() error {
					supported, err := master.SupportsMasterRouting(ctx)
					if err != nil {
						return err
					}
					if !supported {
						return errors.New("the node does not advertise master routing")
					}
					_, err = master.PushRoutingRules(ctx, "master-guid", []map[string]any{{"domain": []string{"a.example"}, "outboundTag": "warp"}})
					if err == nil {
						return errors.New("a rule to a missing outbound was accepted")
					}
					var refusal *runtime.RoutingRefusedError
					if !errors.As(err, &refusal) {
						return fmt.Errorf("push failed before the node's own checks: %w", err)
					}
					if scope == model.ApiScopeNodeSync {
						if refused := node.takeRefused(); !refusal.Forbidden || len(refused) != 1 || refused[0] != "POST /panel/api/xray/masterRouting -> 403" {
							return fmt.Errorf("node-sync push: forbidden=%t, refused requests = %v", refusal.Forbidden, refused)
						}
						return nil
					}
					if refusal.Forbidden || refusal.Reason != `outbound "warp" does not exist on this node` {
						return fmt.Errorf("refusal: forbidden=%t reason=%q, want the missing outbound named", refusal.Forbidden, refusal.Reason)
					}
					hash, err := master.PushRoutingRules(ctx, "master-guid", nil)
					if err != nil {
						return fmt.Errorf("clearing push: %w", err)
					}
					if hash != "" {
						return fmt.Errorf("clearing push left hash %q", hash)
					}
					return nil
				}, nil},
				{"client IP sync is accepted both ways", []string{"FetchAllClientIps", "PushAllClientIps", "FetchClientIpsByGuid"}, func() error {
					ips, err := master.FetchAllClientIps(ctx)
					if err != nil {
						return err
					}
					if err := master.PushAllClientIps(ctx, ips); err != nil {
						return err
					}
					_, err = master.FetchClientIpsByGuid(ctx)
					return err
				}, nil},
				{"host groups, descendants and web cert files are readable", []string{"FetchHostGroups", "GetDescendants", "GetWebCertFiles", "ListInboundOptions", "ListRemoteTags"}, func() error {
					if _, err := master.FetchHostGroups(ctx); err != nil {
						return err
					}
					if _, err := master.GetDescendants(ctx); err != nil {
						return err
					}
					if _, err := master.GetWebCertFiles(ctx); err != nil {
						return err
					}
					if _, err := master.ListInboundOptions(ctx); err != nil {
						return err
					}
					_, err := master.ListRemoteTags(ctx)
					return err
				}, nil},
				{"inbound move requires enrollment and stores a disabled copy", []string{
					"IdentifyInboundMovePeer", "CheckInboundMovePeer", "EnrollInboundMovePeer", "ReserveInboundMovePeer",
					"ApplyInboundMovePeer", "LookupInboundMovePeer", "ReadInboundMoveRecovery", "ResolveInboundMoveSource",
				}, func() error {
					srv := httptest.NewTLSServer(node.srv.Config.Handler)
					defer srv.Close()
					address := srv.Listener.Addr().(*net.TCPAddr)
					pin := sha256.Sum256(srv.Certificate().Raw)
					const token = "move-contract-admin"
					if err := database.GetDB().Create(&model.ApiToken{
						Name: "move-master", Token: crypto.HashTokenSHA256(token), Enabled: true, Scope: model.ApiScopeNodeAdmin,
					}).Error; err != nil {
						return err
					}
					guid, err := (&service.SettingService{}).GetPanelGuid()
					if err != nil {
						return err
					}
					remote := runtime.NewRemote(&model.Node{
						Scheme: "https", Address: address.IP.String(), Port: address.Port, Guid: guid,
						BasePath: "/", ApiToken: token, AllowPrivateAddress: true,
						TlsVerifyMode: "pin", PinnedCertSha256: hex.EncodeToString(pin[:]),
					}, nil)
					peer, err := remote.IdentifyInboundMovePeer(ctx)
					if err != nil {
						return err
					}
					req := runtime.InboundMovePeerRequest{
						Peer: peer, CoordinatorGUID: "move-contract-master", CoordinatorIncarnation: strings.Repeat("b", 64),
					}
					if err := remote.CheckInboundMovePeer(ctx, req); err == nil {
						return errors.New("identity negotiation unexpectedly enrolled the peer")
					} else if !strings.Contains(err.Error(), "HTTP 409") {
						return fmt.Errorf("expected unenrolled peer rejection: %w", err)
					}
					if err := remote.EnrollInboundMovePeer(ctx, req); err != nil {
						return err
					}
					req.OperationID, req.Epoch, req.InboundID = uuid.NewString(), 8, 8
					req.Role, req.Resource, req.KeepDisabled = "destination", "tag:move-contract", true
					payload, err := json.Marshal(service.MoveStagePayload{Inbound: model.Inbound{
						Tag: "move-contract", Port: 51012, Protocol: model.VLESS,
						Settings: "{\"clients\":[]}", StreamSettings: "{}", Sniffing: "{}",
					}})
					if err != nil {
						return err
					}
					digest := sha256.Sum256(payload)
					req.SnapshotDigest = hex.EncodeToString(digest[:])
					if _, err := remote.ReserveInboundMovePeer(ctx, req); err != nil {
						return err
					}
					req.Step, req.Stage, req.RequestDigest = "stage_destination", payload, req.SnapshotDigest
					staged, err := remote.ApplyInboundMovePeer(ctx, req)
					if err != nil {
						return err
					}
					req.Stage = nil
					got, err := remote.LookupInboundMovePeer(ctx, req)
					if err != nil {
						return err
					}
					if got != staged || got.LocalInboundID <= 0 || got.EvidenceDigest != req.RequestDigest {
						return errors.New("stage evidence was not durable")
					}
					option, err := remote.ResolveInboundMoveSource(ctx, &model.Inbound{
						Tag: "move-contract", Port: 51012, Protocol: model.VLESS,
					})
					if err != nil {
						return err
					}
					if option.Id != got.LocalInboundID {
						return errors.New("source lookup did not return the staged local ID")
					}
					state, err := remote.ReadInboundMoveRecovery(ctx, runtime.InboundMovePeerRecoveryRequest{
						Peer: peer, CoordinatorGUID: req.CoordinatorGUID, InboundID: req.InboundID,
					})
					if err != nil {
						return err
					}
					if state.Evidence.HighWaterEpoch != req.Epoch {
						return errors.New("recovery evidence lost the move epoch")
					}
					return nil
				}, nil},
				{"Depletion cutoff uses the advertised capability and validates receiver identity", []string{"SupportsDepletionCutoff", "ConfirmDepletionCutoff"}, func() error {
					if supported, err := master.SupportsDepletionCutoff(ctx, false); err != nil || !supported {
						return fmt.Errorf("depletion cutoff capability is not available: %w", err)
					}
					guid, err := (&service.SettingService{}).GetPanelGuid()
					if err != nil {
						return err
					}
					emails := []string{"absent-depleted-client"}
					if err := master.ConfirmDepletionCutoff(ctx, guid+"-different", emails); err == nil ||
						!strings.Contains(err.Error(), "depletion cutoff receiver identity mismatch") {
						return fmt.Errorf("expected mismatched receiver rejection: %w", err)
					}
					return master.ConfirmDepletionCutoff(ctx, guid, emails)
				}, nil},
				{"Legacy depletion cutoff uses the forced restart route", []string{"TryLegacyDepletionCutoff"}, func() error {
					dispatched, err := master.TryLegacyDepletionCutoff(ctx)
					if !dispatched || (err != nil && !strings.Contains(err.Error(), "rebooting the Xray")) {
						return fmt.Errorf("legacy cutoff dispatched=%t: %w", dispatched, err)
					}
					return nil
				}, nil},
				{"RestartXray is accepted by the node", []string{"RestartXray"}, func() error {
					// No core binary here: only the node's own restart failure may come back.
					if err := master.RestartXray(ctx); err != nil && !strings.Contains(err.Error(), "rebooting the Xray") {
						return err
					}
					return nil
				}, nil},
				{"RestartPanel respects enrollment authority and schedules a restart", []string{"RestartPanel"}, func() error {
					err := master.RestartPanel(ctx)
					if scope == model.ApiScopeNodeSync {
						if err == nil {
							return fmt.Errorf("node-sync unexpectedly restarted the panel")
						}
						if !strings.Contains(err.Error(), "HTTP 403") {
							return fmt.Errorf("node-sync restart should return HTTP 403: %w", err)
						}
						refused := node.takeRefused()
						if len(refused) != 1 || refused[0] != "POST /panel/api/setting/restartPanel -> 403" {
							return fmt.Errorf("refused requests = %v", refused)
						}
						return nil
					}
					if err != nil {
						return err
					}
					select {
					case <-restarts:
						return fmt.Errorf("panel restarted before the response")
					default:
					}
					select {
					case <-restarts:
						return nil
					case <-time.After(6 * time.Second):
						return fmt.Errorf("panel restart was not scheduled")
					}
				}, nil},
				{"DeleteUser detaches the client from the inbound", []string{"DeleteUser"}, func() error {
					_, err := master.DeleteUser(ctx, masterInbound("updated", false), "c3")
					return err
				}, func(t *testing.T) {
					if got := nodeEmails(t); strings.Contains(strings.Join(got, ","), "c3") {
						t.Fatalf("node clients = %v, want c3 gone", got)
					}
				}},
				{"DeleteClient removes the client everywhere", []string{"DeleteClient"}, func() error {
					_, err := master.DeleteClient(ctx, "c2")
					return err
				}, func(t *testing.T) {
					if got := nodeEmails(t); strings.Contains(strings.Join(got, ","), "c2") {
						t.Fatalf("node clients = %v, want c2 gone", got)
					}
				}},
				{"DeleteClient does not verify absence while the runtime is unavailable", []string{"DeleteClient"}, func() error {
					result, err := master.DeleteClient(ctx, "c2")
					if err != nil {
						return err
					}
					if !result.DownstreamPending {
						return fmt.Errorf("receiver verified absence without a runtime")
					}
					return nil
				}, nil},
				{"Bound deletion verifies an absent target without treating the unavailable runtime as complete", []string{"SupportsBoundClientDelete", "BindClientDelete", "DeleteBoundClient"}, func() error {
					if supported, err := master.SupportsBoundClientDelete(ctx); err != nil || !supported {
						return fmt.Errorf("receiver did not advertise bound deletion")
					}
					id, version, err := master.BindClientDelete(ctx, "c2", "")
					if err != nil {
						return fmt.Errorf("check absent binding: %w", err)
					}
					if id != 0 {
						return fmt.Errorf("absent binding returned record ID %d", id)
					}
					result, err := master.DeleteBoundClient(ctx, "c2", version, id)
					if err != nil {
						return fmt.Errorf("verify absent client: %w", err)
					}
					if !result.DownstreamPending {
						return fmt.Errorf("absence without runtime inspection: %+v", result)
					}
					return nil
				}, nil},
				{"Legacy-only delete is denied after a receiver upgrade", []string{"DeleteLegacyClient"}, func() error {
					if _, err := master.DeleteLegacyClient(ctx, "c2"); err == nil {
						return fmt.Errorf("receiver accepted a legacy-only delete")
					}
					return nil
				}, nil},
				{"Conditional replica retirement advertises capability and verifies absent targets without treating unavailable runtime as complete", []string{"SupportsConditionalReplicaRetire", "RetireManagedReplica"}, func() error {
					if supported, err := master.SupportsConditionalReplicaRetire(ctx, false); err != nil || !supported {
						return fmt.Errorf("receiver did not advertise conditional replica retirement: supported=%t err=%w", supported, err)
					}
					masterGuid, guidErr := (&service.SettingService{}).GetPanelGuid()
					if guidErr != nil {
						return fmt.Errorf("panel guid: %w", guidErr)
					}
					result, err := master.RetireManagedReplica(ctx, runtime.RetireReplicaRequest{
						Email:      "c2",
						Identity:   strings.Repeat("a", 64),
						MasterGuid: masterGuid,
					})
					if err != nil {
						return fmt.Errorf("retire absent replica: %w", err)
					}
					if !result.DownstreamPending {
						return fmt.Errorf("replica absence verified without runtime inspection: %+v", result)
					}
					return nil
				}, nil},
				{"DelInbound removes the inbound", []string{"DelInbound"}, func() error {
					return master.DelInbound(ctx, masterInbound("updated", false))
				}, func(t *testing.T) {
					if _, ok := nodeRow(t, contractTag); ok {
						t.Fatal("node still has the inbound")
					}
				}},
				{"DelInbound is idempotent after confirmed absence", []string{"DelInbound"}, func() error {
					return master.DelInbound(ctx, masterInbound("already missing", false))
				}, nil},
				{"UpdateInbound reseeds an inbound confirmed missing", []string{"UpdateInbound"}, func() error {
					inbound := masterInbound("reseeded", false)
					return master.UpdateInbound(ctx, inbound, inbound)
				}, func(t *testing.T) {
					inbound, ok := nodeRow(t, contractTag)
					if !ok || inbound.Remark != "reseeded" {
						t.Fatalf("reseeded inbound = %+v", inbound)
					}
				}},
			}
			covered := map[string]bool{}
			for _, c := range cells {
				for _, m := range c.covers {
					covered[m] = true
				}
			}
			assertEveryRemoteCallCovered(t, covered)
			for _, c := range cells {
				t.Run(c.name, func(t *testing.T) {
					node.takeRefused()
					if err := c.run(); err != nil {
						t.Fatalf("master call failed: %v", err)
					}
					if refused := node.takeRefused(); len(refused) != 0 {
						t.Fatalf("node refused master requests: %v", refused)
					}
					if c.check != nil {
						c.check(t)
					}
				})
			}
		})
	}
}

// Remote methods that never reach the node, or that this table must not run.
var remoteMethodsOutsideContract = map[string]string{
	"SnapshotFetchBudget":         "local retry budgeting",
	"BeginInboundReconcile":       "local retry roster and cursor bookkeeping",
	"Name":                        "local label",
	"RecordAdoptedInbound":        "local fingerprint bookkeeping",
	"AdoptInboundAlias":           "local alias bookkeeping",
	"AdoptedInboundAliases":       "local alias bookkeeping",
	"AdvancePushedInbound":        "local fingerprint bookkeeping",
	"PreparePushedInboundAdvance": "local fingerprint bookkeeping",
	"ForgetPushedInbound":         "local fingerprint bookkeeping",
	"ForgetInbound":               "local bookkeeping for an inbound the node no longer has",
	"UpdatePanel":                 "replaces the node binary; node-sync is denied it on purpose (#6201)",
	"ListTunnels":                 "needs admin or node-admin, covered by TestMasterNodeTunnelContract",
	"ImportTunnel":                "needs admin or node-admin, covered by TestMasterNodeTunnelContract",
	"DeleteTunnel":                "needs admin or node-admin, covered by TestMasterNodeTunnelContract",
	"DialPorts":                   "needs admin or node-admin, covered by TestMasterNodeTunnelContract",
	"FetchEngineRelease":          "needs admin or node-admin, covered by TestMasterNodeTunnelContract",
	"ListEngineReleases":          "needs admin or node-admin, covered by TestMasterNodeTunnelContract",
	"CheckSites":                  "needs admin or node-admin, covered by TestMasterNodeSitesContract",
	"PingGame":                    "needs admin or node-admin, covered by TestMasterNodeSitesContract",
	"CheckCDN":                    "needs admin or node-admin, covered by TestMasterNodeSitesContract",
	"FetchDNS":                    "needs admin or node-admin, covered by TestMasterNodeDNSContract",
	"TestDNS":                     "needs admin or node-admin, covered by TestMasterNodeDNSContract",
	"ChooseDNS":                   "needs admin or node-admin, covered by TestMasterNodeDNSContract",
	"FilesCall":                   "needs admin or node-admin, covered by TestMasterNodeFilesContract",
	"FilesOpen":                   "needs admin or node-admin, covered by TestMasterNodeFilesContract",
	"FilesAppend":                 "needs admin or node-admin, covered by TestMasterNodeFilesContract",
}

// A Remote method with no cell is how activeInbounds and bulkResetTraffic
// drifted out of the node-sync allowlist unnoticed.
func assertEveryRemoteCallCovered(t *testing.T, covered map[string]bool) {
	t.Helper()
	rt := reflect.TypeOf(&runtime.Remote{})
	for i := 0; i < rt.NumMethod(); i++ {
		name := rt.Method(i).Name
		if _, skip := remoteMethodsOutsideContract[name]; skip {
			continue
		}
		if !covered[name] {
			t.Errorf("runtime.Remote.%s has no cell in TestMasterNodeContract", name)
		}
	}
}

// A node-sync token drives inbounds only; managing tunnels needs an admin or node-admin token.
func TestMasterNodeTunnelContract(t *testing.T) {
	portal, err := tunnel.NewPortal(tunnel.PortalSpec{
		Name: "tr1", Address: "203.0.113.10", Port: 8443,
		Engine: model.TunnelEngineBackpack, Transport: "wssmux",
	})
	if err != nil {
		t.Fatalf("NewPortal: %v", err)
	}
	link, err := tunnel.SetupLink(portal)
	if err != nil {
		t.Fatalf("SetupLink: %v", err)
	}
	for _, scope := range []string{model.ApiScopeAdmin, model.ApiScopeNodeAdmin} {
		t.Run(scope, func(t *testing.T) {
			node := startContractNode(t)
			master := node.masterWithToken(t, scope)
			ctx := context.Background()

			imported, err := master.ImportTunnel(ctx, link, "")
			if err != nil || imported.Name != "tr1" || imported.Role != model.TunnelRoleBridge || imported.Id == 0 {
				t.Fatalf("ImportTunnel = %+v (%v), want the bridge end stored on the node", imported, err)
			}
			listed, err := master.ListTunnels(ctx)
			if err != nil || len(listed) != 1 || listed[0].Id != imported.Id {
				t.Fatalf("ListTunnels = %+v (%v), want the imported bridge", listed, err)
			}
			open, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer open.Close()
			dialed, err := master.DialPorts(ctx, "127.0.0.1", []int{open.Addr().(*net.TCPAddr).Port})
			if err != nil || len(dialed) != 1 || !dialed[0].Reachable {
				t.Fatalf("DialPorts = %+v (%v), want the open port reached from the node", dialed, err)
			}
			if _, err := master.FetchEngineRelease(ctx, "backpack", "not-a-version"); err == nil || !strings.Contains(err.Error(), "version") {
				t.Fatalf("FetchEngineRelease = %v, want the node's own refusal of the version", err)
			}
			if _, err := master.FetchEngineRelease(ctx, "rakhsh", "not-a-version"); err == nil || !strings.Contains(err.Error(), "Rakhsh") {
				t.Fatalf("FetchEngineRelease for rakhsh = %v, want the node's refusal naming Rakhsh, which shows the engine travelled", err)
			}
			if _, err := master.ListEngineReleases(ctx, "carrier-pigeon"); err == nil || !strings.Contains(err.Error(), "carrier-pigeon") {
				t.Fatalf("ListEngineReleases = %v, want the node's own refusal of the engine, which shows the call reached it", err)
			}
			if err := master.DeleteTunnel(ctx, imported.Id); err != nil {
				t.Fatalf("DeleteTunnel: %v", err)
			}
			var left int64
			database.GetDB().Model(&model.ServerTunnel{}).Count(&left)
			if left != 0 {
				t.Fatalf("node still has %d tunnel rows", left)
			}
			if refused := node.takeRefused(); len(refused) != 0 {
				t.Fatalf("node refused master requests: %v", refused)
			}
		})
	}
	t.Run(model.ApiScopeNodeSync, func(t *testing.T) {
		node := startContractNode(t)
		master := node.masterWithToken(t, model.ApiScopeNodeSync)
		if _, err := master.ImportTunnel(context.Background(), link, ""); err == nil {
			t.Fatal("a node-sync token was allowed to create a tunnel on the node")
		}
		if _, err := master.ListTunnels(context.Background()); err == nil {
			t.Fatal("a node-sync token was allowed to list the node's tunnels")
		}
		if _, err := master.DialPorts(context.Background(), "127.0.0.1", []int{8443}); err == nil {
			t.Fatal("a node-sync token was allowed to make the node dial out")
		}
		if _, err := master.FetchEngineRelease(context.Background(), "backpack", "v1.8.5"); err == nil {
			t.Fatal("a node-sync token was allowed to make the node download an engine")
		}
		if _, err := master.ListEngineReleases(context.Background(), "backpack"); err == nil {
			t.Fatal("a node-sync token was allowed to make the node read an engine's release list")
		}
	})
}

// gamePingAllowed says whether this machine lets a program ping, and lets loopback stand in for the internet.
func gamePingAllowed(t *testing.T) bool {
	t.Helper()
	_, err := gameping.Ping(t.Context(), []netip.Addr{netip.MustParseAddr("127.0.0.1")}, 1, time.Millisecond, func(gameping.Trip) {})
	return err == nil
}

// A node-sync token may not make the node ask services.
func TestMasterNodeSitesContract(t *testing.T) {
	public := speedtest.Pingable
	speedtest.Pingable = func(a netip.Addr) bool { return a.IsLoopback() || public(a) }
	t.Cleanup(func() { speedtest.Pingable = public })
	site := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer site.Close()
	address := strings.TrimPrefix(site.URL, "http://")
	edgeSite := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer edgeSite.Close()
	_, cdnscan.SitePort, _ = net.SplitHostPort(edgeSite.Listener.Addr().String())
	t.Cleanup(func() { cdnscan.SitePort = "443" })
	start := func(t *testing.T, scope string) (*nodeUnderContract, *runtime.Remote) {
		t.Helper()
		t.Setenv("XUI_DB_FOLDER", t.TempDir())
		node := startContractNode(t)
		return node, node.masterWithToken(t, scope)
	}
	ctx := context.Background()
	for _, scope := range []string{model.ApiScopeAdmin, model.ApiScopeNodeAdmin} {
		t.Run(scope, func(t *testing.T) {
			node, master := start(t, scope)
			results, err := master.CheckSites(ctx, runtime.SiteCheckRequest{Custom: []string{address}})
			if err != nil || len(results) != 1 || results[0].Id != "custom:"+address || results[0].Status != sitecheck.StatusOpen {
				t.Fatalf("CheckSites = %+v (%v), want the address opened from the node", results, err)
			}
			answer, err := master.PingGame(ctx, runtime.GamePingRequest{Addrs: []netip.Addr{netip.MustParseAddr("127.0.0.8")}, Count: 2, GapMs: 100})
			if canPing := gamePingAllowed(t); canPing && (err != nil || answer.Target != "127.0.0.8" || len(answer.Trips) != 2 || answer.Trips[0].Lost) {
				t.Fatalf("PingGame = %+v (%v), want two echoes", answer, err)
			}
			if _, err := master.PingGame(ctx, runtime.GamePingRequest{Addrs: []netip.Addr{netip.MustParseAddr("10.0.0.1")}, Count: 2, GapMs: 100}); err == nil || !strings.Contains(err.Error(), "not a public address") {
				t.Fatalf("PingGame of a private address = %v, want it refused", err)
			}
			edge := netip.MustParseAddr("127.0.0.1")
			checks, err := master.CheckCDN(ctx, runtime.CDNCheckRequest{Addrs: []netip.Addr{edge, netip.MustParseAddr("127.0.0.9")}, Domain: "example.com"})
			if err != nil || len(checks) != 2 || checks[0].State != cdnscan.Answers || checks[1].State != cdnscan.Silent || checks[1].Address != "127.0.0.9" {
				t.Fatalf("CheckCDN = %+v (%v), want a server with the site of another and a silent one", checks, err)
			}
			if _, err := master.CheckCDN(ctx, runtime.CDNCheckRequest{Addrs: []netip.Addr{netip.MustParseAddr("10.0.0.1")}}); err == nil || !strings.Contains(err.Error(), "not a public address") {
				t.Fatalf("CheckCDN of a private address = %v, want it refused", err)
			}
			if refused := node.takeRefused(); len(refused) != 0 {
				t.Fatalf("node refused master requests: %v", refused)
			}
		})
	}
	t.Run(model.ApiScopeNodeSync, func(t *testing.T) {
		_, master := start(t, model.ApiScopeNodeSync)
		if _, err := master.CheckCDN(ctx, runtime.CDNCheckRequest{Addrs: []netip.Addr{netip.MustParseAddr("127.0.0.1")}}); err == nil {
			t.Error("a node-sync token made the node scan a CDN")
		}
		if _, err := master.CheckSites(ctx, runtime.SiteCheckRequest{Custom: []string{address}}); err == nil {
			t.Error("a node-sync token made the node ask a service")
		}
		if _, err := master.PingGame(ctx, runtime.GamePingRequest{Addrs: []netip.Addr{netip.MustParseAddr("127.0.0.8")}, Count: 1, GapMs: 100}); err == nil {
			t.Error("a node-sync token made the node ping")
		}
	})
}

func TestMasterNodeDNSContract(t *testing.T) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	resolver := &dns.Server{PacketConn: conn, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		_ = w.WriteMsg(new(dns.Msg).SetReply(q))
	})}
	go func() { _ = resolver.ActivateAndServe() }()
	address := conn.LocalAddr().String()
	ctx := context.Background()
	want := dnspick.Choice{Main: address, Answer: true}
	for _, scope := range []string{model.ApiScopeAdmin, model.ApiScopeNodeAdmin} {
		t.Run(scope, func(t *testing.T) {
			node := startContractNode(t)
			master := node.masterWithToken(t, scope)
			speeds, err := master.TestDNS(ctx, []string{address})
			if err != nil || len(speeds) != len(dnspick.Catalog)+1 || speeds[len(speeds)-1].Id != address || speeds[len(speeds)-1].PlainReason != "" {
				t.Fatalf("TestDNS = %+v (%v), want the node to ask the address too", speeds, err)
			}
			if err := master.ChooseDNS(ctx, dnspick.Choice{Main: "127.0.0.1:1"}); err == nil || err.Error() != "127.0.0.1:1 does not answer from this server, so nothing was changed" {
				t.Fatalf("choosing a DNS that does not answer = %v", err)
			}
			if err := master.ChooseDNS(ctx, want); err != nil {
				t.Fatal(err)
			}
			if got, manual, err := master.FetchDNS(ctx); err != nil || got != want || manual {
				t.Fatalf("FetchDNS = %+v %v (%v), want %+v", got, manual, err, want)
			}
			if refused := node.takeRefused(); len(refused) != 0 {
				t.Fatalf("node refused master requests: %v", refused)
			}
		})
	}
	t.Run(model.ApiScopeNodeSync, func(t *testing.T) {
		if err := startContractNode(t).masterWithToken(t, model.ApiScopeNodeSync).ChooseDNS(ctx, want); err == nil {
			t.Error("a node-sync token changed the DNS of the node")
		}
	})
}

func TestMasterNodeFilesContract(t *testing.T) {
	ctx := context.Background()
	start := func(t *testing.T, scope string) (*nodeUnderContract, *runtime.Remote, string) {
		t.Helper()
		home := t.TempDir()
		t.Setenv("XUI_FILES_FOLDER", home)
		node := startContractNode(t)
		return node, node.masterWithToken(t, scope), home
	}
	for _, scope := range []string{model.ApiScopeAdmin, model.ApiScopeNodeAdmin} {
		t.Run(scope, func(t *testing.T) {
			node, master, home := start(t, scope)
			plan := files.UploadPlan{Dir: home, Name: "a b.bin", Size: 6}
			var up files.FileUpload
			if err := master.FilesCall(ctx, "upload/start", nil, map[string]any{"plan": plan}, &up); err != nil {
				t.Fatal(err)
			}
			for _, part := range []string{"abc", "def"} {
				got, err := master.FilesAppend(ctx, up.Id, up.Received, []byte(part))
				if err != nil {
					t.Fatal(err)
				}
				up = got
			}
			var job files.FileJob
			if err := master.FilesCall(ctx, "upload/finish", nil, map[string]any{"id": up.Id}, &job); err != nil || job.State != files.JobDone {
				t.Fatalf("finish = %+v (%v)", job, err)
			}
			var list files.FileListing
			if err := master.FilesCall(ctx, "list", nil, nil, &list); err != nil || len(list.Entries) != 1 || list.Entries[0].Name != "a b.bin" || list.Entries[0].Size != 6 {
				t.Fatalf("list = %+v (%v)", list, err)
			}
			resp, err := master.FilesOpen(ctx, "download", url.Values{"path": {job.Result.Made[0]}}, http.Header{"Range": {"bytes=2-"}})
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusPartialContent || string(body) != "cdef" || resp.Header.Get("Content-Encoding") != "" {
				t.Fatalf("download = %d %q %v", resp.StatusCode, body, resp.Header)
			}
			if _, err := master.FilesOpen(ctx, "download", url.Values{"path": {home + "/none"}}, nil); err == nil || err.Error() != files.ErrNotFound.Error() {
				t.Fatalf("download of nothing = %v", err)
			}
			if err := master.FilesCall(ctx, "unlock", nil, map[string]any{}, nil); err != nil {
				t.Fatal(err)
			}
			if err := master.FilesCall(ctx, "list", nil, nil, &list); err != nil || list.UnlockedFor < 890 {
				t.Fatalf("after the unlock = %d s (%v)", list.UnlockedFor, err)
			}
			if err := master.FilesCall(ctx, "lock", nil, map[string]any{}, nil); err != nil {
				t.Fatal(err)
			}
			var made service.FileShareView
			if err := master.FilesCall(ctx, "share", nil, service.FileShareRequest{Path: job.Result.Made[0], Password: true}, &made); err != nil || made.Password == "" || !strings.Contains(made.URL, "://127.0.0.1:2096/f/") {
				t.Fatalf("share = %+v (%v)", made, err)
			}
			if err := master.FilesCall(ctx, "share/stop", nil, map[string]any{"id": made.Id}, nil); err != nil {
				t.Fatal(err)
			}
			if refused := node.takeRefused(); len(refused) != 0 {
				t.Fatalf("node refused master requests: %v", refused)
			}
		})
	}
	t.Run(model.ApiScopeNodeSync, func(t *testing.T) {
		_, master, _ := start(t, model.ApiScopeNodeSync)
		if err := master.FilesCall(ctx, "list", nil, nil, nil); err == nil {
			t.Error("a node-sync token listed the files of the node")
		}
	})
}

func TestRoutingPushNeedsNodeAdminAuthority(t *testing.T) {
	node := startContractNode(t)
	for _, tc := range []struct {
		scope   string
		allowed bool
	}{
		{model.ApiScopeAdmin, true},
		{model.ApiScopeNodeAdmin, true},
		{model.ApiScopeNodeSync, false},
		{model.ApiScopeMonitor, false},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			master := node.masterWithToken(t, tc.scope)
			_, err := master.PushRoutingRules(context.Background(), "master-guid", nil)
			var refusal *runtime.RoutingRefusedError
			forbidden := errors.As(err, &refusal) && refusal.Forbidden
			if tc.allowed && err != nil {
				t.Fatalf("push with a %s token failed: %v", tc.scope, err)
			}
			if !tc.allowed && !forbidden {
				t.Fatalf("push with a %s token = %v, want it forbidden", tc.scope, err)
			}
		})
	}
}
