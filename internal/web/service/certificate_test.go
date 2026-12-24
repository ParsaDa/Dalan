package service

import (
	"crypto/tls"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/certstore"
	"github.com/mhsanaei/3x-ui/v3/internal/certstore/certtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
)

const certDay = 24 * time.Hour

func initCertDB(t *testing.T) (*CertificateService, *certtest.CA) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dir)
	dbtest.InitDB(t, filepath.Join(dir, "x-ui.db"))
	t.Cleanup(func() { certstore.Publish(nil) })
	return &CertificateService{}, certtest.NewCA(t)
}

func uploadCert(t *testing.T, s *CertificateService, ca *certtest.CA, days int, names ...string) CertificateInfo {
	t.Helper()
	c, k := ca.Pair(t, time.Now().Add(-certDay), time.Now().Add(time.Duration(days)*certDay), names...)
	id, err := s.Upload(0, "", c, k)
	if err != nil {
		t.Fatal(err)
	}
	return certByID(t, s, id)
}

func certByID(t *testing.T, s *CertificateService, id int) CertificateInfo {
	t.Helper()
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Id == id {
			return c
		}
	}
	t.Fatalf("certificate %d is not in the list", id)
	return CertificateInfo{}
}

func tlsInbound(tag string, port int, node *int, c CertificateInfo) *model.Inbound {
	stream, _ := json.Marshal(map[string]any{"network": "tcp", "security": "tls", "tlsSettings": map[string]any{
		"certificates": []any{map[string]any{"certificateFile": c.CertFile, "keyFile": c.KeyFile}},
	}})
	return &model.Inbound{
		Tag: tag, Remark: tag, Port: port, NodeID: node, Enable: true, Protocol: model.VLESS,
		Settings: `{"clients":[]}`, StreamSettings: string(stream), UserId: 1,
	}
}

func TestUploadedCertificateIsWrittenPrivatelyAndItsKeyStaysOutOfTheAnswer(t *testing.T) {
	s, ca := initCertDB(t)
	c := uploadCert(t, s, ca, 90, "example.com", "www.example.com")
	if c.Name != "example.com" || !reflect.DeepEqual(c.Domains, []string{"example.com", "www.example.com"}) || c.Issuer != "Test CA" {
		t.Fatalf("got %+v", c)
	}
	if _, err := tls.LoadX509KeyPair(c.CertFile, c.KeyFile); err != nil {
		t.Fatalf("the written pair does not load: %v", err)
	}
	info, err := os.Stat(c.KeyFile)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %v, want 0600", info.Mode().Perm())
	}
	if raw, _ := json.Marshal(c); strings.Contains(string(raw), "PRIVATE KEY") {
		t.Fatal("the API answer carries the private key")
	}

	// A replacement keeps the paths, so whatever uses them moves to the new pair.
	c2, k2 := ca.Pair(t, time.Now().Add(-certDay), time.Now().Add(200*certDay), "example.com")
	if _, err := s.Upload(c.Id, "", c2, k2); err != nil {
		t.Fatal(err)
	}
	after := certByID(t, s, c.Id)
	if after.CertFile != c.CertFile || after.NotAfter <= c.NotAfter {
		t.Fatalf("after the replacement: %+v", after)
	}
	if onDisk, _ := os.ReadFile(c.CertFile); string(onDisk) != c2 {
		t.Fatal("the file still holds the old certificate")
	}
}

func TestUploadRefusesAPairThatCannotServe(t *testing.T) {
	s, ca := initCertDB(t)
	good, _ := ca.Pair(t, time.Now().Add(-certDay), time.Now().Add(certDay), "a.example.com")
	_, otherKey := ca.Pair(t, time.Now().Add(-certDay), time.Now().Add(certDay), "a.example.com")
	expired, expiredKey := ca.Pair(t, time.Now().Add(-9*certDay), time.Now().Add(-certDay), "a.example.com")
	for name, tc := range map[string]struct{ cert, key, want string }{
		"key of another certificate": {good, otherKey, "do not form a valid pair"},
		"expired":                    {expired, expiredKey, "expired on"},
	} {
		if _, err := s.Upload(0, "", tc.cert, tc.key); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}

func TestCertificateInUseIsNotDeleted(t *testing.T) {
	s, ca := initCertDB(t)
	c := uploadCert(t, s, ca, 90, "example.com")
	if err := s.settingService.SetCertFile(c.CertFile); err != nil {
		t.Fatal(err)
	}
	node := 3
	for _, ib := range []*model.Inbound{tlsInbound("in-443", 443, nil, c), tlsInbound("far", 443, &node, c)} {
		if err := database.GetDB().Create(ib).Error; err != nil {
			t.Fatal(err)
		}
	}
	portal := &model.ServerTunnel{
		Name: "de1", Engine: model.TunnelEngineBackpack, Role: model.TunnelRolePortal, Transport: "wss",
		UUID: "u1", Options: map[string]any{"certificate": c.Id},
	}
	if err := database.GetDB().Create(portal).Error; err != nil {
		t.Fatal(err)
	}
	want := []CertificateUse{{Kind: "panel"}, {Kind: "inbound", Name: "in-443"}, {Kind: "tunnel", Name: "de1"}}
	if got := certByID(t, s, c.Id).UsedBy; !reflect.DeepEqual(got, want) {
		t.Fatalf("usedBy = %v, want %v", got, want)
	}
	if err := s.Delete(c.Id); err == nil || !strings.Contains(err.Error(), "panel, inbound in-443, tunnel de1") {
		t.Fatalf("err = %v, want the places that use it", err)
	}
	if cert, _, err := backpack.StoredCertificate(c.Id); err != nil || !strings.Contains(cert, "BEGIN CERTIFICATE") {
		t.Fatalf("a BackPack tunnel cannot read the stored certificate: %v", err)
	}

	free := uploadCert(t, s, ca, 90, "free.example.com")
	if err := s.Delete(free.Id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(free.KeyFile)); !os.IsNotExist(err) {
		t.Fatalf("the key is still on disk after the delete: %v", err)
	}
}

// The owner's rule: a private key of this panel never reaches a node, not even as a path.
func TestStoredCertificateIsRefusedForANodeInbound(t *testing.T) {
	s, ca := initCertDB(t)
	c := uploadCert(t, s, ca, 90, "example.com")
	node := 3
	if err := validateEnabledInboundTLS(tlsInbound("far", 443, &node, c)); err == nil || !strings.Contains(err.Error(), "never sent to a node") {
		t.Fatalf("err = %v, want the refusal", err)
	}
	if err := validateEnabledInboundTLS(tlsInbound("here", 443, nil, c)); err != nil {
		t.Fatalf("the same certificate on this server: %v", err)
	}
	own := CertificateInfo{CertFile: "/etc/x-ui/certs/node.example.com-zzz/fullchain.pem", KeyFile: "/etc/x-ui/certs/node.example.com-zzz/privkey.pem"}
	if err := validateEnabledInboundTLS(tlsInbound("far", 443, &node, own)); err != nil {
		t.Fatalf("a certificate that lives on the node itself: %v", err)
	}
}

func useAuthority(t *testing.T) *certtest.ACME {
	t.Helper()
	addr := certtest.FreeAddr(t)
	ca := certtest.NewACME(t, addr)
	before := authority
	authority = certstore.Authority{Directory: ca.URL + "/dir", Listen: addr}
	t.Cleanup(func() { authority = before })
	return ca
}

func waitIssued(t *testing.T, s *CertificateService, id int) CertificateInfo {
	t.Helper()
	for range 400 {
		if c := certByID(t, s, id); !c.Issuing {
			return c
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("the certificate is still being issued after 10 seconds")
	return CertificateInfo{}
}

func TestIssueByDomainNameThenRenewOnlyWhenDue(t *testing.T) {
	s, _ := initCertDB(t)
	useAuthority(t)
	id, err := s.Issue("", []string{"Panel.Example.com", "cdn.example.com"}, "me@example.com")
	if err != nil {
		t.Fatal(err)
	}
	c := waitIssued(t, s, id)
	if c.LastError != "" || !reflect.DeepEqual(c.Domains, []string{"panel.example.com", "cdn.example.com"}) {
		t.Fatalf("got %+v", c)
	}
	first, err := os.ReadFile(c.CertFile)
	if err != nil {
		t.Fatal(err)
	}

	renewed := func(at time.Time) bool {
		if err := s.RenewDue(at); err != nil {
			t.Fatal(err)
		}
		waitIssued(t, s, id)
		now, err := os.ReadFile(c.CertFile)
		if err != nil {
			t.Fatal(err)
		}
		return string(now) != string(first)
	}
	if renewed(time.Now().Add(50 * certDay)) {
		t.Fatal("renewed with 40 of 90 days left")
	}
	if !renewed(time.Now().Add(62 * certDay)) {
		t.Fatal("not renewed with 28 of 90 days left")
	}
}

func TestFailedRenewalKeepsTheOldCertificateAndSaysWhy(t *testing.T) {
	s, _ := initCertDB(t)
	useAuthority(t)
	id, err := s.Issue("", []string{"panel.example.com"}, "")
	if err != nil {
		t.Fatal(err)
	}
	before := waitIssued(t, s, id)

	l, err := net.Listen("tcp", authority.Listen)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	web := &model.Inbound{Tag: "in-80", Remark: "cdn", Port: 80, Enable: true, Protocol: model.VLESS, Settings: "{}", StreamSettings: "{}"}
	if err := database.GetDB().Create(web).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.Renew(id); err != nil {
		t.Fatal(err)
	}
	after := waitIssued(t, s, id)
	if !strings.Contains(after.LastError, `port 80 is taken by the inbound "cdn"`) {
		t.Fatalf("lastError = %q", after.LastError)
	}
	if after.NotAfter != before.NotAfter || after.CertFile != before.CertFile {
		t.Fatalf("the working certificate changed: %+v", after)
	}
}

// The page stops asking once nothing is being issued, so a request that ends while the list is read
// must not come back as finished with the row as it was before.
func TestListNeverShowsAFinishedRequestWithoutItsResult(t *testing.T) {
	s, _ := initCertDB(t)
	row := &model.Certificate{Name: "a.example.com", Source: model.CertSourceACME, Domains: []string{"a.example.com"}, Folder: "a"}
	db := database.GetDB()
	if err := db.Create(row).Error; err != nil {
		t.Fatal(err)
	}
	issuing.Store(row.Id, true)
	t.Cleanup(func() { issuing.Delete(row.Id) })
	finish := func(tx *gorm.DB) {
		if _, busy := issuing.Load(row.Id); !busy || tx.Statement.Table != "certificates" {
			return
		}
		if err := db.Exec("UPDATE certificates SET last_error = 'refused' WHERE id = ?", row.Id).Error; err != nil {
			t.Error(err)
		}
		issuing.Delete(row.Id)
	}
	if err := db.Callback().Query().After("gorm:query").Register("test:finish", finish); err != nil {
		t.Fatal(err)
	}
	if got := certByID(t, s, row.Id); !got.Issuing && got.LastError == "" {
		t.Fatalf("listed as finished without a result: %+v", got)
	}
	if got := certByID(t, s, row.Id); got.Issuing || got.LastError != "refused" {
		t.Fatalf("the next list = %+v, want the result", got)
	}
}

func TestSyncRestoresFilesAndAdoptsThePairThePanelServes(t *testing.T) {
	s, ca := initCertDB(t)
	stored := uploadCert(t, s, ca, 90, "example.com")
	if err := os.RemoveAll(certstore.Dir()); err != nil { // a database moved to a new server
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	write := func(days int) {
		c, k := ca.Pair(t, time.Now().Add(-80*certDay), time.Now().Add(time.Duration(days)*certDay), "old-panel.example.com")
		if err := os.WriteFile(certFile, []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keyFile, []byte(k), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(5)
	if err := s.settingService.SetCertFile(certFile); err != nil {
		t.Fatal(err)
	}
	if err := s.settingService.SetKeyFile(keyFile); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second start must not add it again
		if err := s.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tls.LoadX509KeyPair(stored.CertFile, stored.KeyFile); err != nil {
		t.Fatalf("the stored pair was not written again: %v", err)
	}
	list, err := s.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v; want the stored one and the adopted one", list, err)
	}
	if list[1].Source != model.CertSourceFile || list[1].CertFile != certFile || list[1].Name != "old-panel.example.com" {
		t.Fatalf("adopted = %+v", list[1])
	}

	expiring, err := s.ExpiringCertificates(time.Now())
	if err != nil || len(expiring) != 1 || expiring[0].Name != "old-panel.example.com" {
		t.Fatalf("expiring = %+v, %v; want the one with 5 days left", expiring, err)
	}
	write(90) // renewed by the program that owns it
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	if expiring, _ = s.ExpiringCertificates(time.Now()); len(expiring) != 0 {
		t.Fatalf("still expiring after its owner renewed it: %+v", expiring)
	}
}

func TestDatabaseImportKeepsTheCertificateThisPanelServes(t *testing.T) {
	s, ca := initCertDB(t)
	mine := uploadCert(t, s, ca, 90, "example.com")
	if err := s.settingService.SetCertFile(mine.CertFile); err != nil {
		t.Fatal(err)
	}
	kept := captureHostBoundSettings()
	// Stand in for the import: the same name belongs to another machine's certificate now.
	if err := database.GetDB().Model(&model.Certificate{}).Where("id = ?", mine.Id).
		Updates(map[string]any{"folder": "example.com-other", "domains": `["example.com"]`}).Error; err != nil {
		t.Fatal(err)
	}
	restoreHostBoundSettings(kept)
	if err := s.Sync(); err != nil {
		t.Fatal(err)
	}
	list, err := s.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if list[1].CertFile != mine.CertFile || !reflect.DeepEqual(list[1].UsedBy, []CertificateUse{{Kind: "panel"}}) {
		t.Fatalf("this panel's own certificate = %+v", list[1])
	}
}

func TestSubscriptionAddressFollowsTheVisitedDomain(t *testing.T) {
	initCertDB(t)
	s := &SettingService{}
	if err := s.saveSetting("subDomain", "a.example.com,b.example.com"); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{
		"b.example.com:2053": "http://b.example.com:2096",
		"192.0.2.1":          "http://a.example.com:2096",
	} {
		if got := s.BuildSubURIBase(host); got != want {
			t.Errorf("visited %s: %s, want %s", host, got, want)
		}
	}
}
