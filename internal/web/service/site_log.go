package service

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/sitecheck"
	"github.com/mhsanaei/3x-ui/v3/internal/sitelog"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const (
	// siteListLasts is how long a node keeps recording for a managing panel that stopped asking.
	siteListLasts = 24 * time.Hour
	siteNodeEvery = time.Minute
	sitePruneAt   = time.Hour
	// siteSyncRounds bounds how long one node with a large backlog holds up the rest.
	siteSyncRounds = 5
	maxSitePage    = 200

	SiteServiceOther = "other"
)

// siteLog is the one recorder of this process: the core has one log, whichever service value reads it.
var siteLog struct {
	mu      sync.Mutex
	store   *sitelog.Store
	tracker *sitelog.Tracker
	pending []sitelog.Visit
	// problems says per node why its visits are missing.
	problems map[int]string
	pulledAt time.Time
	prunedAt time.Time

	// syncing keeps two rounds over the nodes from running at once.
	syncing sync.Mutex
}

// SiteLogService records which sites chosen clients open, on this server and on the nodes it manages.
type SiteLogService struct {
	tunnels TunnelService
	nodes   NodeService
	xray    XrayService
}

// recordedClients lists the clients this server records, for its own admin or for the panel that manages it.
func recordedClients(db *gorm.DB) ([]string, error) {
	emails := []string{}
	err := db.Model(&model.SiteLogClient{}).
		Where("owner = ? OR seen_at >= ?", model.SiteLogHere, time.Now().Add(-siteListLasts).Unix()).
		Where("email IN (?)", db.Model(&model.ClientRecord{}).Select("email")).
		Distinct().Order("email").Pluck("email", &emails).Error
	return emails, err
}

// renameSiteLogTx keeps a renamed client recorded, with what was recorded so far.
func renameSiteLogTx(tx *gorm.DB, from, to string) error {
	if err := tx.Where("email = ?", to).Delete(&model.SiteLogClient{}).Error; err != nil {
		return err
	}
	renamed := tx.Model(&model.SiteLogClient{}).Where("email = ?", from).Update("email", to)
	if renamed.Error != nil || renamed.RowsAffected == 0 {
		return renamed.Error
	}
	siteLog.mu.Lock()
	defer siteLog.mu.Unlock()
	if siteLog.store != nil {
		return siteLog.store.Rename(from, to)
	}
	return nil
}

// Open starts reading the core's log. It must run before the core starts.
func (s *SiteLogService) Open() error {
	siteLog.mu.Lock()
	if siteLog.store != nil {
		siteLog.mu.Unlock()
		return nil
	}
	store, err := sitelog.Open(filepath.Join(config.GetDBFolderPath(), "sites.db"))
	if err != nil {
		siteLog.mu.Unlock()
		return err
	}
	siteLog.store = store
	siteLog.problems = map[int]string{}
	siteLog.pulledAt, siteLog.prunedAt = time.Time{}, time.Time{}
	siteLog.tracker = sitelog.NewTracker(func(v sitelog.Visit) {
		siteLog.mu.Lock()
		siteLog.pending = append(siteLog.pending, v)
		siteLog.mu.Unlock()
	})
	xray.SiteReader = siteLog.tracker
	siteLog.mu.Unlock()
	return s.apply()
}

// Close writes what is still held and stops recording.
func (s *SiteLogService) Close() {
	if err := s.flush(); err != nil {
		logger.Warning("sites: keep the last visits failed:", err)
	}
	siteLog.mu.Lock()
	defer siteLog.mu.Unlock()
	if siteLog.store != nil {
		_ = siteLog.store.Close()
		siteLog.store = nil
	}
}

func openSites() (*sitelog.Store, *sitelog.Tracker, error) {
	siteLog.mu.Lock()
	defer siteLog.mu.Unlock()
	if siteLog.store == nil {
		return nil, nil, errors.New("the record of visited sites is not open")
	}
	return siteLog.store, siteLog.tracker, nil
}

// apply makes the recorder follow the list: whoever left it is no longer read, and what was kept is deleted.
func (s *SiteLogService) apply() error {
	store, tracker, err := openSites()
	if err != nil {
		return err
	}
	emails, err := recordedClients(database.GetDB())
	if err != nil {
		return err
	}
	tracker.Track(emails)
	siteLog.mu.Lock()
	siteLog.pending = slices.DeleteFunc(siteLog.pending, func(v sitelog.Visit) bool {
		return !slices.Contains(emails, v.Email)
	})
	siteLog.mu.Unlock()
	return store.KeepOnly(emails)
}

func (s *SiteLogService) flush() error {
	store, tracker, err := openSites()
	if err != nil {
		return err
	}
	tracker.Tick(time.Now())
	siteLog.mu.Lock()
	visits := siteLog.pending
	siteLog.pending = nil
	siteLog.mu.Unlock()
	return store.Add(visits)
}

// Record switches the recording of clients on or off; switching off also deletes what was recorded about them.
func (s *SiteLogService) Record(emails []string, on bool) error {
	db := database.GetDB()
	before, err := recordedClients(db)
	if err != nil {
		return err
	}
	if on {
		known := []string{}
		if err := db.Model(&model.ClientRecord{}).Where("email IN ?", emails).Pluck("email", &known).Error; err != nil {
			return err
		}
		if len(known) == 0 {
			return errors.New("no such client")
		}
		err = keepRecording(db, known, model.SiteLogHere)
	} else {
		err = db.Where("email IN ? AND owner = ?", emails, model.SiteLogHere).Delete(&model.SiteLogClient{}).Error
	}
	if err != nil {
		return err
	}
	siteLog.mu.Lock()
	siteLog.pulledAt = time.Time{}
	siteLog.mu.Unlock()
	return s.follow(len(before))
}

func keepRecording(db *gorm.DB, emails []string, owner string) error {
	if len(emails) == 0 {
		return nil
	}
	now := time.Now().Unix()
	rows := make([]model.SiteLogClient, len(emails))
	for i, email := range emails {
		rows[i] = model.SiteLogClient{Email: email, Owner: owner, Since: now, SeenAt: now}
	}
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "email"}, {Name: "owner"}}, DoUpdates: clause.AssignmentColumns([]string{"seen_at"}),
	}).CreateInBatches(rows, 200).Error
}

// follow applies a changed list. The core only restarts when recording starts or ends as a whole.
func (s *SiteLogService) follow(before int) error {
	if err := s.apply(); err != nil {
		return err
	}
	after, err := recordedClients(database.GetDB())
	if err != nil {
		return err
	}
	if (before == 0) != (len(after) == 0) {
		s.xray.SetToNeedRestart()
	}
	return nil
}

// Sync is what a node does for the panel that manages it: take the list, give back the new visits.
func (s *SiteLogService) Sync(request runtime.SiteSyncRequest) (*runtime.SiteSyncResult, error) {
	db := database.GetDB()
	before, err := recordedClients(db)
	if err != nil {
		return nil, err
	}
	var asked []string
	if err := db.Model(&model.SiteLogClient{}).Where("owner = ?", model.SiteLogManager).Pluck("email", &asked).Error; err != nil {
		return nil, err
	}
	dropped := slices.DeleteFunc(asked, func(email string) bool { return slices.Contains(request.Emails, email) })
	err = db.Transaction(func(tx *gorm.DB) error {
		for _, chunk := range chunkStrings(dropped, sqlInChunk) {
			if err := tx.Where("owner = ? AND email IN ?", model.SiteLogManager, chunk).Delete(&model.SiteLogClient{}).Error; err != nil {
				return err
			}
		}
		return keepRecording(tx, request.Emails, model.SiteLogManager)
	})
	if err != nil {
		return nil, err
	}
	if err := s.follow(len(before)); err != nil {
		return nil, err
	}
	if err := s.flush(); err != nil {
		return nil, err
	}
	store, _, err := openSites()
	if err != nil {
		return nil, err
	}
	rev := request.Rev
	if request.Epoch != store.Epoch {
		rev = 0
	}
	rows, err := store.Since(rev, request.Emails)
	return &runtime.SiteSyncResult{Epoch: store.Epoch, Rows: rows}, err
}

// Tick writes new visits, and from time to time collects those of the nodes and deletes the old ones.
func (s *SiteLogService) Tick(ctx context.Context) error {
	if err := s.flush(); err != nil {
		return err
	}
	now := time.Now()
	siteLog.mu.Lock()
	pull := now.Sub(siteLog.pulledAt) >= siteNodeEvery
	prune := now.Sub(siteLog.prunedAt) >= sitePruneAt
	if pull {
		siteLog.pulledAt = now
	}
	if prune {
		siteLog.prunedAt = now
	}
	siteLog.mu.Unlock()
	if prune {
		store, _, err := openSites()
		if err != nil {
			return err
		}
		if err := store.Prune(now); err != nil {
			return err
		}
	}
	if !pull {
		return nil
	}
	// A list nobody renewed runs out, and a deleted client leaves it, without any call to notice.
	if err := s.apply(); err != nil {
		return err
	}
	return s.pullNodes(ctx)
}

func (s *SiteLogService) pullNodes(ctx context.Context) error {
	siteLog.syncing.Lock()
	defer siteLog.syncing.Unlock()
	store, _, err := openSites()
	if err != nil {
		return err
	}
	emails := []string{}
	if err := database.GetDB().Model(&model.SiteLogClient{}).Where("owner = ?", model.SiteLogHere).
		Order("email").Pluck("email", &emails).Error; err != nil {
		return err
	}
	told, err := store.CursorNodes()
	if err != nil {
		return err
	}
	if len(emails) == 0 && len(told) == 0 {
		return nil
	}
	nodes, err := s.nodes.ListOperational()
	if err != nil {
		return err
	}
	problems := map[int]string{}
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, node := range nodes {
		if !node.Enable || (len(emails) == 0 && !slices.Contains(told, node.Id)) {
			continue
		}
		wg.Go(func() {
			if err := s.pullNode(ctx, store, node.Id, emails); err != nil {
				mu.Lock()
				problems[node.Id] = err.Error()
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	siteLog.mu.Lock()
	siteLog.problems = problems
	siteLog.mu.Unlock()
	return nil
}

func (s *SiteLogService) pullNode(ctx context.Context, store *sitelog.Store, node int, emails []string) error {
	remote, err := s.tunnels.remoteFor(node)
	if err != nil {
		return err
	}
	for range siteSyncRounds {
		epoch, rev, err := store.Cursor(node)
		if err != nil {
			return err
		}
		result, err := remote.SyncSites(ctx, runtime.SiteSyncRequest{Emails: emails, Epoch: epoch, Rev: rev})
		if err != nil {
			return err
		}
		if len(emails) == 0 {
			return store.ForgetNode(node)
		}
		// A node answers only for clients it was asked about; anything else is not taken.
		wanted := slices.DeleteFunc(result.Rows, func(v sitelog.SiteVisit) bool { return !slices.Contains(emails, v.Email) })
		if err := store.Copy(node, result.Epoch, wanted); err != nil {
			return err
		}
		if len(result.Rows) < sitelog.MaxSync {
			return nil
		}
	}
	return nil
}

// SiteCounts is how many connections opened, were blocked by a rule, or failed.
type SiteCounts struct {
	Opened  int64 `json:"opened" example:"412"`
	Blocked int64 `json:"blocked" example:"9"`
	Failed  int64 `json:"failed" example:"3"`
}

func (c *SiteCounts) add(outcome string, count int64) {
	switch outcome {
	case sitelog.OutcomeBlocked:
		c.Blocked += count
	case sitelog.OutcomeFailed:
		c.Failed += count
	default:
		c.Opened += count
	}
}

func (c SiteCounts) total() int64 { return c.Opened + c.Blocked + c.Failed }

// SiteLogEntry is a recorded client with their totals of the last seven days.
type SiteLogEntry struct {
	SiteCounts
	Email string `json:"email" example:"ali"`
	Since int64  `json:"since" example:"1763600000"`
	// Managed means the panel that manages this server asked for it, so it is switched there.
	Managed bool `json:"managed" example:"false"`
}

// SiteServiceTotal is one service of the list, or "other", with its totals.
type SiteServiceTotal struct {
	SiteCounts
	Id string `json:"id" example:"youtube"`
}

// SiteVisitRow is a visit with the service it belongs to and the server it happened on.
type SiteVisitRow struct {
	sitelog.SiteVisit
	Service string `json:"service" example:"youtube"`
	// Server is empty for this server.
	Server string `json:"server" example:"Germany"`
}

// SiteNodeProblem is a server whose visits could not be collected.
type SiteNodeProblem struct {
	Server string `json:"server" example:"Germany"`
	Error  string `json:"error" example:"this server needs Dalan 0.8.1 or newer"`
}

// SiteReport is what recorded clients opened in the last seven days.
type SiteReport struct {
	Clients  []SiteLogEntry     `json:"clients"`
	Services []SiteServiceTotal `json:"services"`
	Visits   []SiteVisitRow     `json:"visits"`
	Total    int64              `json:"total" example:"128"`
	Page     int                `json:"page" example:"1"`
	PageSize int                `json:"pageSize" example:"50"`
	Problems []SiteNodeProblem  `json:"problems"`
}

// SiteReportQuery narrows the visits of a report. An empty field means everything.
type SiteReportQuery struct {
	Email    string `form:"email"`
	Service  string `form:"service"`
	Outcome  string `form:"outcome"`
	Search   string `form:"search"`
	Page     int    `form:"page"`
	PageSize int    `form:"pageSize"`
}

func serviceOfHost(host string) string {
	if id := sitecheck.ServiceOf(host); id != "" {
		return id
	}
	return SiteServiceOther
}

// Recorded lists the clients whose sites are recorded.
func (s *SiteLogService) Recorded() ([]SiteLogEntry, error) {
	db := database.GetDB()
	emails, err := recordedClients(db)
	if err != nil {
		return nil, err
	}
	var rows []model.SiteLogClient
	if err := db.Find(&rows).Error; err != nil {
		return nil, err
	}
	entries := make([]SiteLogEntry, len(emails))
	for i, email := range emails {
		entries[i] = SiteLogEntry{Email: email, Managed: true}
		for _, row := range rows {
			if row.Email != email {
				continue
			}
			if entries[i].Since == 0 || row.Since < entries[i].Since {
				entries[i].Since = row.Since
			}
			if row.Owner == model.SiteLogHere {
				entries[i].Managed = false
			}
		}
	}
	return entries, nil
}

func (s *SiteLogService) Report(query SiteReportQuery) (*SiteReport, error) {
	if err := s.flush(); err != nil {
		return nil, err
	}
	store, _, err := openSites()
	if err != nil {
		return nil, err
	}
	clients, err := s.Recorded()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	totals, err := store.Totals(now, sitelog.Filter{})
	if err != nil {
		return nil, err
	}
	report := &SiteReport{Clients: clients, Services: []SiteServiceTotal{}, Visits: []SiteVisitRow{}, Problems: []SiteNodeProblem{}}
	byEmail := map[string]*SiteLogEntry{}
	for i := range clients {
		byEmail[clients[i].Email] = &clients[i]
	}
	services := map[string]*SiteServiceTotal{}
	for _, t := range totals {
		if entry := byEmail[t.Email]; entry != nil {
			entry.add(t.Outcome, t.Count)
		}
		if query.Email != "" && t.Email != query.Email {
			continue
		}
		id := serviceOfHost(t.Host)
		if services[id] == nil {
			services[id] = &SiteServiceTotal{Id: id}
		}
		services[id].add(t.Outcome, t.Count)
	}
	for _, total := range services {
		report.Services = append(report.Services, *total)
	}
	slices.SortFunc(report.Services, func(a, b SiteServiceTotal) int {
		if (a.Id == SiteServiceOther) != (b.Id == SiteServiceOther) {
			if a.Id == SiteServiceOther {
				return 1
			}
			return -1
		}
		if a.total() != b.total() {
			return int(b.total() - a.total())
		}
		return strings.Compare(a.Id, b.Id)
	})

	filter := sitelog.Filter{Email: query.Email, Outcome: query.Outcome, Search: query.Search, Page: max(query.Page, 1), PageSize: query.PageSize}
	if filter.PageSize < 1 || filter.PageSize > maxSitePage {
		filter.PageSize = 50
	}
	if query.Service != "" {
		filter.Hosts = func(host string) bool { return serviceOfHost(host) == query.Service }
	}
	visits, total, err := store.List(now, filter)
	if err != nil {
		return nil, err
	}
	names, err := s.nodeNames()
	if err != nil {
		return nil, err
	}
	for _, v := range visits {
		report.Visits = append(report.Visits, SiteVisitRow{SiteVisit: v, Service: serviceOfHost(v.Host), Server: names[v.NodeId]})
	}
	report.Total, report.Page, report.PageSize = total, filter.Page, filter.PageSize
	siteLog.mu.Lock()
	for id, problem := range siteLog.problems {
		report.Problems = append(report.Problems, SiteNodeProblem{Server: names[id], Error: problem})
	}
	siteLog.mu.Unlock()
	slices.SortFunc(report.Problems, func(a, b SiteNodeProblem) int { return strings.Compare(a.Server, b.Server) })
	return report, nil
}

func (s *SiteLogService) nodeNames() (map[int]string, error) {
	nodes, err := s.nodes.ListOperational()
	if err != nil {
		return nil, err
	}
	names := map[int]string{}
	for _, n := range nodes {
		names[n.Id] = n.Name
	}
	return names, nil
}
