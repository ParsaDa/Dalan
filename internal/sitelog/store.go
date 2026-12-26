package sitelog

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	// Keep is how long a visit can be seen; older ones are deleted.
	Keep = 7 * 24 * time.Hour

	// MaxSync bounds the rows one answer to a managing panel carries.
	MaxSync = 2000

	// manyHosts is the one row the rest of an hour goes to once a client has opened this many places.
	hostsPerHour = 500
	manyHosts    = "*"
	writeBatch   = 200
)

// SiteVisit is what one client did at one site within one hour, over one path and with one outcome.
type SiteVisit struct {
	Id int64 `json:"id" gorm:"primaryKey;autoIncrement" example:"18"`
	// NodeId is the server it happened on; 0 is this one.
	NodeId  int    `json:"nodeId" gorm:"uniqueIndex:idx_visit,priority:1" example:"0"`
	Email   string `json:"email" gorm:"uniqueIndex:idx_visit,priority:2;index:idx_email_last,priority:1" example:"ali"`
	Hour    int64  `json:"hour" gorm:"uniqueIndex:idx_visit,priority:3" example:"1763600400"`
	Host    string `json:"host" gorm:"uniqueIndex:idx_visit,priority:4" example:"www.youtube.com"`
	Path    string `json:"path" gorm:"uniqueIndex:idx_visit,priority:5" example:"tunnel-de-main"`
	Outcome string `json:"outcome" gorm:"uniqueIndex:idx_visit,priority:6" example:"opened"`
	Reason  string `json:"reason" example:""`
	Count   int64  `json:"count" example:"12"`
	FirstAt int64  `json:"firstAt" example:"1763600460"`
	LastAt  int64  `json:"lastAt" gorm:"index:idx_email_last,priority:2" example:"1763602920"`
	// Rev grows with every change, so a managing panel can ask for what changed since it last asked.
	Rev int64 `json:"rev" gorm:"index" example:"4021"`
}

type cursor struct {
	NodeId int `gorm:"primaryKey;autoIncrement:false"`
	Epoch  string
	Rev    int64
}

type identity struct {
	Id    int `gorm:"primaryKey;autoIncrement:false"`
	Epoch string
}

// Store keeps visits in a database file of their own, so no backup of the panel carries them.
type Store struct {
	db    *gorm.DB
	Epoch string

	mu    sync.Mutex
	rev   int64
	hosts map[string]map[string]bool
	hour  int64
}

func Open(path string) (*Store, error) {
	// Created here first, so the file is never readable by others even for a moment.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	_ = file.Close()
	db, err := gorm.Open(sqlite.Open(path+"?_journal_mode=DELETE&_busy_timeout=10000&_synchronous=NORMAL&_txlock=immediate"),
		&gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, hosts: map[string]map[string]bool{}}
	if err := s.prepare(); err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) prepare() error {
	if err := s.db.AutoMigrate(&SiteVisit{}, &cursor{}, &identity{}); err != nil {
		return err
	}
	var id identity
	err := s.db.First(&id, 1).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		raw := make([]byte, 8)
		_, _ = rand.Read(raw)
		id = identity{Id: 1, Epoch: hex.EncodeToString(raw)}
		err = s.db.Create(&id).Error
	}
	if err != nil {
		return err
	}
	s.Epoch = id.Epoch
	if err := s.db.Model(&SiteVisit{}).Select("COALESCE(MAX(rev), 0)").Scan(&s.rev).Error; err != nil {
		return err
	}
	// Deleted rows take their numbers along; starting from the clock keeps a cursor that saw them behind.
	s.rev = max(s.rev, time.Now().UnixMicro())
	return nil
}

func (s *Store) Close() error {
	db, err := s.db.DB()
	if err != nil {
		return err
	}
	return db.Close()
}

var visitKey = []clause.Column{
	{Name: "node_id"}, {Name: "email"}, {Name: "hour"}, {Name: "host"}, {Name: "path"}, {Name: "outcome"},
}

// Add counts visits seen on this server.
func (s *Store) Add(visits []Visit) error {
	if len(visits) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	type key struct {
		email, host, path, outcome string
		hour                       int64
	}
	rows := map[key]*SiteVisit{}
	order := []SiteVisit{}
	var keys []key
	for _, v := range visits {
		at := v.At.Unix()
		k := key{v.Email, s.boundHost(v.Email, v.Host, at), v.Path, v.Outcome, at - at%3600}
		row := rows[k]
		if row == nil {
			row = &SiteVisit{Email: k.email, Hour: k.hour, Host: k.host, Path: k.path, Outcome: k.outcome, FirstAt: at, LastAt: at}
			rows[k] = row
			keys = append(keys, k)
		}
		row.Count++
		row.FirstAt, row.LastAt = min(row.FirstAt, at), max(row.LastAt, at)
		if v.Reason != "" {
			row.Reason = v.Reason
		}
	}
	rev := s.rev
	for _, k := range keys {
		rev++
		rows[k].Rev = rev
		order = append(order, *rows[k])
	}
	err := s.db.Clauses(clause.OnConflict{Columns: visitKey, DoUpdates: clause.Assignments(map[string]any{
		"count":    gorm.Expr("site_visits.count + excluded.count"),
		"first_at": gorm.Expr("MIN(site_visits.first_at, excluded.first_at)"),
		"last_at":  gorm.Expr("MAX(site_visits.last_at, excluded.last_at)"),
		"reason":   gorm.Expr("excluded.reason"),
		"rev":      gorm.Expr("excluded.rev"),
	})}).CreateInBatches(order, writeBatch).Error
	if err == nil {
		s.rev = rev
	}
	return err
}

// boundHost sends a client that opens very many places in an hour, such as a file-sharing program, to one row.
func (s *Store) boundHost(email, host string, at int64) string {
	if hour := at - at%3600; hour > s.hour {
		s.hour, s.hosts = hour, map[string]map[string]bool{}
	}
	seen := s.hosts[email]
	if seen == nil {
		seen = map[string]bool{}
		s.hosts[email] = seen
	}
	if seen[host] {
		return host
	}
	if len(seen) >= hostsPerHour {
		return manyHosts
	}
	seen[host] = true
	return host
}

// Since returns the visits of this server that changed after rev, oldest change first.
func (s *Store) Since(rev int64, emails []string) ([]SiteVisit, error) {
	rows := []SiteVisit{}
	err := s.db.Where("node_id = 0 AND rev > ? AND email IN ?", rev, emails).Order("rev").Limit(MaxSync).Find(&rows).Error
	return rows, err
}

// Cursor is how far the visits of a node have been copied here.
func (s *Store) Cursor(node int) (epoch string, rev int64, err error) {
	var c cursor
	err = s.db.First(&c, "node_id = ?", node).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", 0, nil
	}
	return c.Epoch, c.Rev, err
}

// Copy stores the visits a node reported and moves its cursor in the same step.
func (s *Store) Copy(node int, epoch string, rows []SiteVisit) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Transaction(func(tx *gorm.DB) error {
		known, rev, err := (&Store{db: tx}).Cursor(node)
		if err != nil {
			return err
		}
		if known != epoch {
			rev = 0
		}
		next := s.rev
		copies := make([]SiteVisit, len(rows))
		for i, r := range rows {
			rev = max(rev, r.Rev)
			next++
			r.Id, r.NodeId, r.Rev = 0, node, next
			copies[i] = r
		}
		if len(copies) > 0 {
			err := tx.Clauses(clause.OnConflict{
				Columns: visitKey, DoUpdates: clause.AssignmentColumns([]string{"count", "first_at", "last_at", "reason", "rev"}),
			}).CreateInBatches(copies, writeBatch).Error
			if err != nil {
				return err
			}
		}
		if err := tx.Save(&cursor{NodeId: node, Epoch: epoch, Rev: rev}).Error; err != nil {
			return err
		}
		s.rev = next
		return nil
	})
}

// CursorNodes lists the nodes that were asked to record.
func (s *Store) CursorNodes() ([]int, error) {
	nodes := []int{}
	return nodes, s.db.Model(&cursor{}).Pluck("node_id", &nodes).Error
}

func (s *Store) ForgetNode(node int) error {
	return s.db.Where("node_id = ?", node).Delete(&cursor{}).Error
}

// Forget deletes everything recorded about clients.
func (s *Store) Forget(emails []string) error {
	if len(emails) == 0 {
		return nil
	}
	return s.db.Where("email IN ?", emails).Delete(&SiteVisit{}).Error
}

// KeepOnly deletes what is recorded about anyone who is not in emails.
func (s *Store) KeepOnly(emails []string) error {
	q := s.db.Where("1 = 1")
	if len(emails) > 0 {
		q = s.db.Where("email NOT IN ?", emails)
	}
	return q.Delete(&SiteVisit{}).Error
}

func (s *Store) Rename(from, to string) error {
	if err := s.Forget([]string{to}); err != nil {
		return err
	}
	return s.db.Model(&SiteVisit{}).Where("email = ?", from).Update("email", to).Error
}

// Prune deletes the visits that are older than Keep.
func (s *Store) Prune(now time.Time) error {
	return s.db.Where("last_at < ?", now.Add(-Keep).Unix()).Delete(&SiteVisit{}).Error
}

// Filter narrows a report. An empty field means everything.
type Filter struct {
	Email   string
	Outcome string
	Search  string
	// Hosts keeps the visits whose host passes, for the filter by service.
	Hosts    func(host string) bool
	Page     int
	PageSize int
}

// HostTotal is how often clients opened one host, by outcome.
type HostTotal struct {
	Email   string
	Host    string
	Outcome string
	Count   int64
}

func (s *Store) scope(now time.Time, f Filter) *gorm.DB {
	q := s.db.Model(&SiteVisit{}).Where("last_at >= ?", now.Add(-Keep).Unix())
	if f.Email != "" {
		q = q.Where("email = ?", f.Email)
	}
	return q
}

// Totals counts connections per client, host and outcome.
func (s *Store) Totals(now time.Time, f Filter) ([]HostTotal, error) {
	totals := []HostTotal{}
	err := s.scope(now, f).Select("email, host, outcome, SUM(count) AS count").Group("email, host, outcome").Scan(&totals).Error
	return totals, err
}

// List returns one page of visits, newest first, and how many there are.
func (s *Store) List(now time.Time, f Filter) ([]SiteVisit, int64, error) {
	q := s.scope(now, f)
	if f.Outcome != "" {
		q = q.Where("outcome = ?", f.Outcome)
	}
	if search := strings.ToLower(strings.TrimSpace(f.Search)); search != "" {
		q = q.Where("instr(host, ?) > 0", search)
	}
	if f.Hosts != nil {
		var hosts []string
		if err := q.Session(&gorm.Session{}).Distinct().Pluck("host", &hosts).Error; err != nil {
			return nil, 0, err
		}
		kept := []string{}
		for _, h := range hosts {
			if f.Hosts(h) {
				kept = append(kept, h)
			}
		}
		q = q.Where("host IN ?", kept)
	}
	q = q.Session(&gorm.Session{})
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []SiteVisit{}
	err := q.Order("last_at DESC, id DESC").Offset((max(f.Page, 1) - 1) * f.PageSize).Limit(f.PageSize).Find(&rows).Error
	return rows, total, err
}
