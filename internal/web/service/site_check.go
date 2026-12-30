package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/sitecheck"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/tunnelroute"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
)

const (
	siteCheckLastKey   = "siteCheckLast"
	siteCheckCustomKey = "siteCheckCustom"

	SitePathDirect  = "direct"
	SitePathTunnel  = "tunnel"
	SitePathReverse = "reverse"
	SitePathNode    = "node"

	siteRunTimeout = 3 * time.Minute
	// A node answers one batch per call, so a call stays short and results arrive bit by bit.
	siteNodeBatch = 9
)

// ErrSiteCheckRunning is returned by Start while a check is already under way.
var ErrSiteCheckRunning = errors.New("a check is already running")

// SiteCheckPath is one way out of this server, or another server, that services are tested over.
type SiteCheckPath struct {
	Key  string `json:"key" example:"tunnel:3"`
	Kind string `json:"kind" example:"tunnel"`
	// Name is the tunnel or node; it is empty for this server's own internet.
	Name string `json:"name" example:"de-main"`
}

// SiteCheckColumn is one path of a run with what each service answered over it.
type SiteCheckColumn struct {
	SiteCheckPath
	Results []sitecheck.SiteResult `json:"results"`
	// Error says why the whole path could not be tested.
	Error string `json:"error" example:""`
}

// SiteCheckState is the last run, live while Running, with what a new one can test.
type SiteCheckState struct {
	Running    bool              `json:"running" example:"false"`
	StartedAt  int64             `json:"startedAt" example:"1763600000"`
	FinishedAt int64             `json:"finishedAt" example:"1763600024"`
	Columns    []SiteCheckColumn `json:"columns"`
	Paths      []SiteCheckPath   `json:"paths"`
	Sites      []sitecheck.Site  `json:"sites"`
	Custom     []string          `json:"custom"`
}

type siteRun struct {
	Running    bool              `json:"-"`
	StartedAt  int64             `json:"startedAt"`
	FinishedAt int64             `json:"finishedAt"`
	Columns    []SiteCheckColumn `json:"columns"`
}

// siteChecks is shared by every service value: a server runs one check at a time.
var siteChecks struct {
	mu     sync.Mutex
	loaded bool
	last   siteRun
	cancel context.CancelFunc
}

type SiteCheckService struct {
	settings SettingService
	tunnels  TunnelService
	nodes    NodeService
}

func (s *SiteCheckService) custom() []string {
	list := []string{}
	if raw, err := s.settings.getString(siteCheckCustomKey); err == nil {
		_ = json.Unmarshal([]byte(raw), &list)
	}
	return list
}

// SetCustom replaces the addresses the admin added to the list.
func (s *SiteCheckService) SetCustom(addresses []string) error {
	names := []string{}
	for _, a := range addresses {
		site, err := sitecheck.Custom(a)
		if err != nil {
			return err
		}
		if !slices.Contains(names, site.Name) {
			names = append(names, site.Name)
		}
	}
	if len(names) > sitecheck.MaxCustom {
		return fmt.Errorf("at most %d addresses can be added", sitecheck.MaxCustom)
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return err
	}
	return s.settings.saveSetting(siteCheckCustomKey, string(raw))
}

func siteList(custom []string) []sitecheck.Site {
	sites := slices.Clone(sitecheck.Catalog)
	for _, a := range custom {
		if site, err := sitecheck.Custom(a); err == nil {
			sites = append(sites, site)
		}
	}
	return sites
}

// Paths lists this server, its tunnels that lead out, and the servers it manages.
func (s *SiteCheckService) Paths() ([]SiteCheckPath, error) {
	paths := []SiteCheckPath{{Key: SitePathDirect, Kind: SitePathDirect}}
	tunnels, err := s.tunnels.GetAll()
	if err != nil {
		return nil, err
	}
	for _, t := range tunnels {
		if tunnelroute.Routable(t) {
			paths = append(paths, SiteCheckPath{Key: SitePathTunnel + ":" + strconv.Itoa(t.Id), Kind: SitePathTunnel, Name: t.Name})
		}
	}
	reverse, err := reversePortals()
	if err != nil {
		return nil, err
	}
	for _, r := range reverse {
		if r.Enable && r.NodeId == 0 {
			paths = append(paths, SiteCheckPath{Key: SitePathReverse + ":" + r.Tag, Kind: SitePathReverse, Name: r.Tag})
		}
	}
	nodes, err := s.nodes.ListOperational()
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		if n.Enable {
			paths = append(paths, SiteCheckPath{Key: SitePathNode + ":" + strconv.Itoa(n.Id), Kind: SitePathNode, Name: n.Name})
		}
	}
	return paths, nil
}

func (s *SiteCheckService) load() {
	if siteChecks.loaded {
		return
	}
	siteChecks.loaded = true
	if raw, err := s.settings.getString(siteCheckLastKey); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &siteChecks.last)
	}
}

func (s *SiteCheckService) State() (SiteCheckState, error) {
	paths, err := s.Paths()
	if err != nil {
		return SiteCheckState{}, err
	}
	custom := s.custom()
	siteChecks.mu.Lock()
	defer siteChecks.mu.Unlock()
	s.load()
	last := siteChecks.last
	return SiteCheckState{
		Running: last.Running, StartedAt: last.StartedAt, FinishedAt: last.FinishedAt,
		Columns: cloneColumns(last.Columns), Paths: paths, Sites: siteList(custom), Custom: custom,
	}, nil
}

func cloneColumns(columns []SiteCheckColumn) []SiteCheckColumn {
	out := make([]SiteCheckColumn, len(columns))
	for i, c := range columns {
		out[i] = c
		out[i].Results = append([]sitecheck.SiteResult{}, c.Results...)
	}
	return out
}

// Start tests every service over the given paths, or over all of them when none is named.
func (s *SiteCheckService) Start(keys []string) error {
	paths, err := s.Paths()
	if err != nil {
		return err
	}
	if len(keys) > 0 {
		paths = slices.DeleteFunc(paths, func(p SiteCheckPath) bool { return !slices.Contains(keys, p.Key) })
	}
	if len(paths) == 0 {
		return errors.New("none of the chosen servers and tunnels can be tested now")
	}
	custom := s.custom()

	siteChecks.mu.Lock()
	defer siteChecks.mu.Unlock()
	s.load()
	if siteChecks.last.Running {
		return ErrSiteCheckRunning
	}
	ctx, cancel := context.WithTimeout(context.Background(), siteRunTimeout)
	columns := make([]SiteCheckColumn, len(paths))
	for i, p := range paths {
		columns[i] = SiteCheckColumn{SiteCheckPath: p, Results: []sitecheck.SiteResult{}}
	}
	siteChecks.cancel = cancel
	siteChecks.last = siteRun{Running: true, StartedAt: time.Now().Unix(), Columns: columns}
	go s.run(ctx, cancel, paths, custom)
	return nil
}

func (s *SiteCheckService) Stop() {
	siteChecks.mu.Lock()
	defer siteChecks.mu.Unlock()
	if siteChecks.cancel != nil {
		siteChecks.cancel()
	}
}

func (s *SiteCheckService) run(ctx context.Context, cancel context.CancelFunc, paths []SiteCheckPath, custom []string) {
	defer cancel()
	var wg sync.WaitGroup
	for i, p := range paths {
		add := func(results ...sitecheck.SiteResult) {
			siteChecks.mu.Lock()
			defer siteChecks.mu.Unlock()
			column := &siteChecks.last.Columns[i]
			column.Results = append(column.Results, results...)
		}
		wg.Go(func() {
			if err := s.runPath(ctx, p, custom, add); err != nil && ctx.Err() == nil {
				siteChecks.mu.Lock()
				siteChecks.last.Columns[i].Error = err.Error()
				siteChecks.mu.Unlock()
			}
		})
	}
	wg.Wait()

	siteChecks.mu.Lock()
	siteChecks.last.Running, siteChecks.cancel = false, nil
	siteChecks.last.FinishedAt = time.Now().Unix()
	raw, err := json.Marshal(siteChecks.last)
	siteChecks.mu.Unlock()
	if err == nil {
		err = s.settings.saveSetting(siteCheckLastKey, string(raw))
	}
	if err != nil {
		logger.Warning("service check: keep the result failed:", err)
	}
}

func ownInternet() sitecheck.Path {
	return sitecheck.Path{Dial: (&net.Dialer{}).DialContext, Ping: sitecheck.PingHere}
}

func (s *SiteCheckService) runPath(ctx context.Context, p SiteCheckPath, custom []string, add func(...sitecheck.SiteResult)) error {
	_, ref, _ := strings.Cut(p.Key, ":")
	switch p.Kind {
	case SitePathNode:
		id, err := strconv.Atoi(ref)
		if err != nil {
			return err
		}
		return s.runOnNode(ctx, id, custom, add)
	case SitePathTunnel:
		id, err := strconv.Atoi(ref)
		if err != nil {
			return err
		}
		dial, linkAddr, err := s.tunnels.SpeedtestLink(id)
		if err != nil {
			return err
		}
		sitecheck.Run(ctx, sitecheck.Through(dial, linkAddr), siteList(custom), func(r sitecheck.SiteResult) { add(r) })
	case SitePathReverse:
		dial, linkAddr, err := s.tunnels.SpeedtestReverse(ref)
		if err != nil {
			return err
		}
		sitecheck.Run(ctx, sitecheck.Through(dial, linkAddr), siteList(custom), func(r sitecheck.SiteResult) { add(r) })
	default:
		sitecheck.Run(ctx, ownInternet(), siteList(custom), func(r sitecheck.SiteResult) { add(r) })
	}
	return nil
}

func (s *SiteCheckService) runOnNode(ctx context.Context, id int, custom []string, add func(...sitecheck.SiteResult)) error {
	remote, err := s.tunnels.remoteFor(id)
	if err != nil {
		return err
	}
	batches := slices.Collect(slices.Chunk(siteList(custom), siteNodeBatch))
	errs := make([]error, len(batches))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 3)
	for i, batch := range batches {
		request := runtime.SiteCheckRequest{}
		for _, site := range batch {
			if site.Category == sitecheck.CategoryCustom {
				request.Custom = append(request.Custom, site.Name)
			} else {
				request.Ids = append(request.Ids, site.Id)
			}
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			results, err := remote.CheckSites(ctx, request)
			if errs[i] = err; err == nil {
				add(results...)
			}
		})
	}
	wg.Wait()
	// Every batch fails for the same reason, so one is enough to show.
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// CheckHere tests a part of the list from this server's own internet; a managing panel asks for it.
func (s *SiteCheckService) CheckHere(ctx context.Context, request runtime.SiteCheckRequest) ([]sitecheck.SiteResult, error) {
	if len(request.Ids)+len(request.Custom) > 2*siteNodeBatch {
		return nil, fmt.Errorf("at most %d services can be asked for at once", 2*siteNodeBatch)
	}
	sites := []sitecheck.Site{}
	for _, site := range sitecheck.Catalog {
		if slices.Contains(request.Ids, site.Id) {
			sites = append(sites, site)
		}
	}
	for _, address := range request.Custom {
		site, err := sitecheck.Custom(address)
		if err != nil {
			return nil, err
		}
		sites = append(sites, site)
	}
	var mu sync.Mutex
	results := []sitecheck.SiteResult{}
	sitecheck.Run(ctx, ownInternet(), sites, func(r sitecheck.SiteResult) {
		mu.Lock()
		defer mu.Unlock()
		results = append(results, r)
	})
	return results, nil
}
