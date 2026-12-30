package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/certstore"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
)

const (
	settingAcmeAccountKey = "acmeAccountKeyPem"
	issueTimeout          = 4 * time.Minute
	expiryWarning         = 14 * 24 * time.Hour
)

// CertificateUse is one place that presents a stored certificate.
type CertificateUse struct {
	Kind string `json:"kind" example:"inbound"` // panel, sub, inbound or tunnel
	Name string `json:"name" example:"Germany"`
}

// CertificateInfo is a stored certificate as the API shows it: everything but the key.
type CertificateInfo struct {
	Id        int              `json:"id" example:"1"`
	Name      string           `json:"name" example:"example.com"`
	Source    string           `json:"source" example:"acme"` // upload, file or acme
	Domains   []string         `json:"domains" example:"[\"example.com\",\"cdn.example.com\"]"`
	Issuer    string           `json:"issuer" example:"Let's Encrypt"`
	NotBefore int64            `json:"notBefore" example:"1766534400"`
	NotAfter  int64            `json:"notAfter" example:"1774310400"` // unix seconds, 0 while nothing was issued yet
	CertFile  string           `json:"certFile" example:"/etc/x-ui/certs/example.com-k3x9/fullchain.pem"`
	KeyFile   string           `json:"keyFile" example:"/etc/x-ui/certs/example.com-k3x9/privkey.pem"`
	Email     string           `json:"email" example:""`
	Issuing   bool             `json:"issuing" example:"false"`
	LastError string           `json:"lastError" example:""`
	UsedBy    []CertificateUse `json:"usedBy"`
}

// CertificateService keeps the certificates this panel serves and hands out as presets.
type CertificateService struct {
	settingService SettingService
}

// authority is where new certificates come from; a test points it at its own.
var authority = certstore.LetsEncrypt

// issuing holds the certificates being fetched now. The check needs the one port 80, so only one runs at a time.
var (
	issuing   sync.Map
	issueTurn sync.Mutex
)

func certificateFiles(c *model.Certificate) (certFile, keyFile string) {
	if c.Source == model.CertSourceFile {
		return c.CertFile, c.KeyFile
	}
	if c.CertPEM == "" {
		return "", ""
	}
	return certstore.Files(c.Folder)
}

func (s *CertificateService) all() ([]model.Certificate, error) {
	var rows []model.Certificate
	return rows, database.GetDB().Order("id").Find(&rows).Error
}

func (s *CertificateService) get(id int) (*model.Certificate, error) {
	var row model.Certificate
	err := database.GetDB().First(&row, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, common.NewError("certificate not found")
	}
	return &row, err
}

// List returns every stored certificate with the places that use it.
func (s *CertificateService) List() ([]CertificateInfo, error) {
	// Taken before the rows: a request that ends in between must not show an old row as final.
	busy := map[int]bool{}
	issuing.Range(func(id, _ any) bool {
		busy[id.(int)] = true
		return true
	})
	rows, err := s.all()
	if err != nil {
		return nil, err
	}
	out := make([]CertificateInfo, 0, len(rows))
	for i := range rows {
		c := &rows[i]
		uses, err := s.usedBy(c)
		if err != nil {
			return nil, err
		}
		certFile, keyFile := certificateFiles(c)
		out = append(out, CertificateInfo{
			Id: c.Id, Name: c.Name, Source: c.Source, Domains: c.Domains, Issuer: c.Issuer,
			NotBefore: c.NotBefore, NotAfter: c.NotAfter, CertFile: certFile, KeyFile: keyFile,
			Email: c.Email, Issuing: busy[c.Id], LastError: c.LastError, UsedBy: uses,
		})
	}
	return out, nil
}

func (s *CertificateService) usedBy(c *model.Certificate) ([]CertificateUse, error) {
	uses := []CertificateUse{}
	certFile, _ := certificateFiles(c)
	if certFile != "" {
		if web, err := s.settingService.GetCertFile(); err == nil && web == certFile {
			uses = append(uses, CertificateUse{Kind: "panel"})
		}
		if sub, err := s.settingService.GetSubCertFile(); err == nil && sub == certFile {
			uses = append(uses, CertificateUse{Kind: "sub"})
		}
		quoted, _ := json.Marshal(certFile)
		var inbounds []model.Inbound
		if err := database.GetDB().Select("id", "tag", "remark", "stream_settings").
			Where("node_id IS NULL AND (stream_settings LIKE ? OR (protocol = ? AND settings LIKE ?))",
				"%"+string(quoted)+"%", model.TUIC, "%"+string(quoted)+"%").
			Order("id").Find(&inbounds).Error; err != nil {
			return nil, err
		}
		for _, ib := range inbounds {
			uses = append(uses, CertificateUse{Kind: "inbound", Name: cmp.Or(ib.Remark, ib.Tag)})
		}
	}
	var tunnels []model.ServerTunnel
	if err := database.GetDB().Order("id").Find(&tunnels).Error; err != nil {
		return nil, err
	}
	for _, t := range tunnels {
		if tunnelPresents(t, c.Id, certFile) {
			uses = append(uses, CertificateUse{Kind: "tunnel", Name: t.Name})
		}
	}
	return uses, nil
}

func tunnelPresents(t model.ServerTunnel, id int, certFile string) bool {
	if t.Engine == model.TunnelEngineBackpack {
		return t.Role == model.TunnelRolePortal && backpack.CertificateID(t) == id
	}
	path, _ := t.Options["cert_path"].(string)
	return certFile != "" && path == certFile
}

func freeName(name string, except int) error {
	var taken int64
	if err := database.GetDB().Model(&model.Certificate{}).Where("name = ? AND id <> ?", name, except).Count(&taken).Error; err != nil {
		return err
	}
	if taken > 0 {
		return common.NewErrorf("a certificate named %q already exists", name)
	}
	return nil
}

func newFolder(domain string) string {
	return strings.NewReplacer("*", "wildcard", ":", "-").Replace(domain) + "-" + strings.ToLower(random.Seq(6))
}

func describe(c *model.Certificate, info certstore.Info) {
	c.Domains, c.Issuer = info.Domains, info.Issuer
	c.NotBefore, c.NotAfter = info.NotBefore.Unix(), info.NotAfter.Unix()
	c.LastError = ""
}

// Upload stores a pair the admin pasted. With an id it replaces that certificate, so everything
// that uses it moves to the new pair.
func (s *CertificateService) Upload(id int, name, certPEM, keyPEM string) (int, error) {
	certPEM, keyPEM = strings.TrimSpace(certPEM)+"\n", strings.TrimSpace(keyPEM)+"\n"
	info, err := certstore.Inspect([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return 0, err
	}
	if time.Now().After(info.NotAfter) {
		return 0, common.NewErrorf("this certificate expired on %s", info.NotAfter.Format(time.DateOnly))
	}
	row := &model.Certificate{Source: model.CertSourceUpload}
	if id > 0 {
		if row, err = s.get(id); err != nil {
			return 0, err
		}
		if row.Source != model.CertSourceUpload {
			return 0, common.NewError("only an uploaded certificate can be replaced by hand")
		}
	}
	row.Name = cmp.Or(strings.TrimSpace(name), row.Name, info.Domains[0])
	if err := freeName(row.Name, row.Id); err != nil {
		return 0, err
	}
	row.Folder = cmp.Or(row.Folder, newFolder(info.Domains[0]))
	row.CertPEM, row.KeyPEM = certPEM, keyPEM
	describe(row, info)
	err = s.store(row)
	return row.Id, err
}

// Link adds a pair that another program on this server renews, such as acme.sh or certbot.
func (s *CertificateService) Link(name, certFile, keyFile string) (int, error) {
	row := &model.Certificate{
		Source: model.CertSourceFile, CertFile: strings.TrimSpace(certFile), KeyFile: strings.TrimSpace(keyFile),
	}
	if certstore.Holds(row.CertFile) || certstore.Holds(row.KeyFile) {
		return 0, common.NewError("this file already belongs to the certificate section")
	}
	if err := readLinked(row); err != nil {
		return 0, err
	}
	var same int64
	if err := database.GetDB().Model(&model.Certificate{}).Where("cert_file = ?", row.CertFile).Count(&same).Error; err != nil {
		return 0, err
	}
	if same > 0 {
		return 0, common.NewError("this certificate file is already in the list")
	}
	row.Name = cmp.Or(strings.TrimSpace(name), row.Domains[0])
	if err := freeName(row.Name, 0); err != nil {
		return 0, err
	}
	err := s.store(row)
	return row.Id, err
}

func readLinked(c *model.Certificate) error {
	certPEM, err := os.ReadFile(c.CertFile)
	if err != nil {
		return err
	}
	keyPEM, err := os.ReadFile(c.KeyFile)
	if err != nil {
		return err
	}
	info, err := certstore.Inspect(certPEM, keyPEM)
	if err != nil {
		return err
	}
	describe(c, info)
	return nil
}

// store saves the row, writes its files and lets everything that serves certificates see them.
func (s *CertificateService) store(row *model.Certificate) error {
	if row.Source != model.CertSourceFile && row.CertPEM != "" {
		if err := certstore.Write(row.Folder, []byte(row.CertPEM), []byte(row.KeyPEM)); err != nil {
			return err
		}
	}
	if err := database.GetDB().Save(row).Error; err != nil {
		return err
	}
	if err := s.publish(); err != nil {
		return err
	}
	// BackPack holds its own copy of the pair, so its tunnels have to be handed the new one.
	if err := new(TunnelService).ReconcileEngines(); err != nil {
		logger.Warning("certificates: tunnel engines:", err)
	}
	return nil
}

func (s *CertificateService) publish() error {
	rows, err := s.all()
	if err != nil {
		return err
	}
	sources := make([]certstore.Source, 0, len(rows))
	for i := range rows {
		if certFile, keyFile := certificateFiles(&rows[i]); certFile != "" {
			sources = append(sources, certstore.Source{CertFile: certFile, KeyFile: keyFile})
		}
	}
	certstore.Publish(sources)
	return nil
}

// Delete removes a certificate that nothing uses any more.
func (s *CertificateService) Delete(id int) error {
	row, err := s.get(id)
	if err != nil {
		return err
	}
	if _, busy := issuing.Load(id); busy {
		return common.NewError("this certificate is being issued right now")
	}
	uses, err := s.usedBy(row)
	if err != nil {
		return err
	}
	if len(uses) > 0 {
		names := make([]string, 0, len(uses))
		for _, u := range uses {
			names = append(names, strings.TrimSpace(u.Kind+" "+u.Name))
		}
		return common.NewErrorf("this certificate is still in use by: %s", strings.Join(names, ", "))
	}
	if err := database.GetDB().Delete(row).Error; err != nil {
		return err
	}
	if row.Source != model.CertSourceFile {
		if err := certstore.Remove(row.Folder); err != nil {
			logger.Warning("certificates: remove files:", err)
		}
	}
	return s.publish()
}

// Issue asks the authority for a certificate over port 80. It returns once the request is accepted;
// the row then reports the result.
func (s *CertificateService) Issue(name string, domains []string, email string) (int, error) {
	domains, err := certstore.NormalizeDomains(domains)
	if err != nil {
		return 0, err
	}
	row := &model.Certificate{
		Name: cmp.Or(strings.TrimSpace(name), domains[0]), Source: model.CertSourceACME,
		Domains: domains, Email: strings.TrimSpace(email), Folder: newFolder(domains[0]),
	}
	if err := freeName(row.Name, 0); err != nil {
		return 0, err
	}
	if err := database.GetDB().Create(row).Error; err != nil {
		return 0, err
	}
	return row.Id, s.Renew(row.Id)
}

// Renew fetches an issued certificate again in the background.
func (s *CertificateService) Renew(id int) error {
	row, err := s.get(id)
	if err != nil {
		return err
	}
	if row.Source != model.CertSourceACME {
		return common.NewError("only a certificate issued by this panel can be renewed here")
	}
	if _, busy := issuing.LoadOrStore(id, true); busy {
		return common.NewError("this certificate is being issued right now")
	}
	go func() {
		defer issuing.Delete(id)
		if err := s.fetch(row); err != nil {
			logger.Warningf("certificates: %s: %v", row.Name, err)
		}
	}()
	return nil
}

func (s *CertificateService) fetch(row *model.Certificate) error {
	issueTurn.Lock()
	defer issueTurn.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), issueTimeout)
	defer cancel()
	certPEM, keyPEM, err := s.order(ctx, row)
	if err != nil {
		if saveErr := database.GetDB().Model(row).Update("last_error", err.Error()).Error; saveErr != nil {
			logger.Warning("certificates: save the result:", saveErr)
		}
		return err
	}
	info, err := certstore.Inspect([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return err
	}
	row.CertPEM, row.KeyPEM = certPEM, keyPEM
	describe(row, info)
	return s.store(row)
}

func (s *CertificateService) order(ctx context.Context, row *model.Certificate) (certPEM, keyPEM string, err error) {
	account, err := s.settingService.getString(settingAcmeAccountKey)
	if err != nil {
		return "", "", err
	}
	if account == "" {
		if account, err = certstore.NewAccountKey(); err != nil {
			return "", "", err
		}
		if err := s.settingService.saveSetting(settingAcmeAccountKey, account); err != nil {
			return "", "", err
		}
	}
	certPEM, keyPEM, err = authority.Issue(ctx, account, row.Email, row.Domains)
	if errors.Is(err, certstore.ErrPortBusy) {
		return "", "", errors.New(s.portBusyReason())
	}
	return certPEM, keyPEM, err
}

func (s *CertificateService) portBusyReason() string {
	holder := "another program"
	var inbound model.Inbound
	if err := database.GetDB().Select("remark", "tag").Where("port = 80 AND node_id IS NULL AND enable = ?", true).
		Limit(1).Find(&inbound).Error; err == nil && inbound.Tag != "" {
		holder = fmt.Sprintf("the inbound %q", cmp.Or(inbound.Remark, inbound.Tag))
	} else if port, err := s.settingService.GetPort(); err == nil && port == 80 {
		holder = "the panel itself"
	} else if port, err := s.settingService.GetSubPort(); err == nil && port == 80 {
		holder = "the subscription server"
	}
	return fmt.Sprintf("port 80 is taken by %s; free it for a minute and try again", holder)
}

// RenewDue starts the renewal of every issued certificate in the last third of its life.
func (s *CertificateService) RenewDue(now time.Time) error {
	rows, err := s.all()
	if err != nil {
		return err
	}
	for i := range rows {
		c := &rows[i]
		if c.Source != model.CertSourceACME || c.NotAfter == 0 || (c.NotAfter-now.Unix())*3 > c.NotAfter-c.NotBefore {
			continue
		}
		if err := s.Renew(c.Id); err != nil {
			logger.Warningf("certificates: %s: %v", c.Name, err)
		}
	}
	return nil
}

// Sync brings the store in line at startup: files lost with a move to another server are written
// again, linked files are read again, and the pairs the panel already serves join the list.
func (s *CertificateService) Sync() error {
	if err := s.adoptServed(); err != nil {
		return err
	}
	rows, err := s.all()
	if err != nil {
		return err
	}
	for i := range rows {
		c := &rows[i]
		if c.Source != model.CertSourceFile {
			if c.CertPEM == "" {
				continue
			}
			if err := certstore.Write(c.Folder, []byte(c.CertPEM), []byte(c.KeyPEM)); err != nil {
				return err
			}
			continue
		}
		before := *c
		if err := readLinked(c); err != nil {
			c.LastError = err.Error()
		}
		if c.NotAfter != before.NotAfter || c.LastError != before.LastError {
			if err := database.GetDB().Save(c).Error; err != nil {
				return err
			}
		}
	}
	return s.publish()
}

func (s *CertificateService) adoptServed() error {
	for _, pair := range []func() (string, error){s.settingService.GetCertFile, s.settingService.GetSubCertFile} {
		certFile, err := pair()
		if err != nil {
			return err
		}
		if certFile == "" || certstore.Holds(certFile) {
			continue
		}
		keyFile, err := s.settingService.GetKeyFile()
		if web, _ := s.settingService.GetCertFile(); web != certFile {
			keyFile, err = s.settingService.GetSubKeyFile()
		}
		if err != nil {
			return err
		}
		var known int64
		if err := database.GetDB().Model(&model.Certificate{}).Where("cert_file = ?", certFile).Count(&known).Error; err != nil {
			return err
		}
		if known > 0 {
			continue
		}
		if _, err := s.Link("", certFile, keyFile); err != nil {
			logger.Warningf("certificates: %s is not in the list: %v", certFile, err)
		}
	}
	return nil
}

// servedCertificates are the stored certificates written at the given paths.
func servedCertificates(db *gorm.DB, paths ...string) ([]model.Certificate, error) {
	var rows, served []model.Certificate
	if err := db.Where("folder <> ''").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, c := range rows {
		if certFile, _ := certstore.Files(c.Folder); slices.Contains(paths, certFile) {
			served = append(served, c)
		}
	}
	return served, nil
}

// keepServedCertificates puts this machine's own certificates back after a database import.
func keepServedCertificates(db *gorm.DB, served []model.Certificate) error {
	for _, c := range served {
		var same int64
		if err := db.Model(&model.Certificate{}).Where("folder = ?", c.Folder).Count(&same).Error; err != nil {
			return err
		}
		if same > 0 {
			continue
		}
		if err := db.Model(&model.Certificate{}).Where("name = ?", c.Name).Count(&same).Error; err != nil {
			return err
		}
		if same > 0 {
			c.Name = c.Folder // unique, and starts with the domain
		}
		c.Id = 0
		if err := db.Create(&c).Error; err != nil {
			return err
		}
	}
	return nil
}

// ExpiringCertificates are the certificates that need attention: within two weeks of their end,
// or a third of their life when they live shorter than six weeks.
func (s *CertificateService) ExpiringCertificates(now time.Time) ([]model.Certificate, error) {
	rows, err := s.all()
	if err != nil {
		return nil, err
	}
	out := []model.Certificate{}
	for _, c := range rows {
		window := min(int64(expiryWarning.Seconds()), (c.NotAfter-c.NotBefore)/3)
		if c.NotAfter > 0 && c.NotAfter-now.Unix() < window {
			out = append(out, c)
		}
	}
	return out, nil
}

func init() {
	forwarder.DalanCertificate = func(name string) (string, string, bool) {
		settings := SettingService{}
		var own []certstore.Source
		for _, pair := range []func() (string, error){settings.GetCertFile, settings.GetSubCertFile} {
			certFile, _ := pair()
			own = append(own, certstore.Source{CertFile: certFile})
		}
		own[0].KeyFile, _ = settings.GetKeyFile()
		own[1].KeyFile, _ = settings.GetSubKeyFile()
		src, ok := certstore.Find(name, own...)
		return src.CertFile, src.KeyFile, ok
	}
	backpack.StoredCertificate = func(id int) (certPEM, keyPEM string, err error) {
		c, err := new(CertificateService).get(id)
		if err != nil {
			return "", "", err
		}
		if c.Source != model.CertSourceFile {
			if c.CertPEM == "" {
				return "", "", common.NewErrorf("the certificate %q was not issued yet", c.Name)
			}
			return c.CertPEM, c.KeyPEM, nil
		}
		cert, err := os.ReadFile(c.CertFile)
		if err != nil {
			return "", "", err
		}
		key, err := os.ReadFile(c.KeyFile)
		return string(cert), string(key), err
	}
}

var errStoredCertificateOnNode = errors.New("a certificate of this panel is never sent to a node; give the path of a certificate that is on the node itself")

// refuseStoredCertificate keeps the panel's own certificates out of what a node is told to run.
func refuseStoredCertificate(inbound *model.Inbound) error {
	config := inbound.StreamSettings
	if inbound.Protocol == model.TUIC {
		config += inbound.Settings
	}
	if !strings.Contains(config, "fullchain.pem") { // the name every stored pair is written under
		return nil
	}
	rows, err := new(CertificateService).all()
	if err != nil {
		return err
	}
	for i := range rows {
		if rows[i].Source == model.CertSourceFile || rows[i].Folder == "" {
			continue
		}
		certFile, _ := certstore.Files(rows[i].Folder)
		if quoted, _ := json.Marshal(certFile); strings.Contains(config, string(quoted)) {
			return errStoredCertificateOnNode
		}
	}
	return nil
}
