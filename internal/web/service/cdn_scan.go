package service

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/cdnscan"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
)

const (
	cdnScanLimit   = 24 * time.Hour // a scan can be held, and then be forgotten
	cdnNodeTries   = 3
	maxTypedRanges = 200
)

var errCDNScanRuns = errors.New("a scan of a CDN is already running")

// CDNProvider is a CDN whose ranges can be scanned.
type CDNProvider struct {
	Id   string `json:"id" example:"arvan"`
	Name string `json:"name" example:"ArvanCloud"`
	// List is where the CDN publishes its ranges, and Addresses how many the built-in copy holds.
	List      string `json:"list" example:"https://www.arvancloud.ir/en/ips.txt"`
	Addresses int    `json:"addresses" example:"2300"`
}

// CDNTarget is what a scan looks for: a way to the other end of a tunnel, or any answer from one server.
type CDNTarget struct {
	Key  string `json:"key" example:"tunnel:3"`
	Kind string `json:"kind" example:"tunnel"`
	Name string `json:"name" example:"netherlands"`
	// TunnelId and Domain are set for a tunnel, whose settings name the domain.
	TunnelId int    `json:"tunnelId" example:"3"`
	Domain   string `json:"domain" example:"cdn.example.com"`
	// Node is the server the scan runs on, empty for this one.
	Node string `json:"node" example:""`
	// Elsewhere marks a tunnel another server connects that this panel does not manage, so it is scanned there.
	Elsewhere bool `json:"elsewhere" example:"false"`
	// InUse are the addresses the tunnel tries first now.
	InUse []string `json:"inUse"`
}

// CDNScanState is the scan that runs, or the last one since the panel started, with what a new one can use.
type CDNScanState struct {
	Running bool `json:"running" example:"false"`
	Paused  bool `json:"paused" example:"false"`
	// Finishing says that the search was ended early to test what it had found.
	Finishing bool   `json:"finishing" example:"false"`
	Stopped   bool   `json:"stopped" example:"false"`
	Provider  string `json:"provider" example:"arvan"`
	Target    string `json:"target" example:"tunnel:3"`
	Domain    string `json:"domain" example:"cdn.example.com"`
	// Addresses is how many the scanned ranges hold. BuiltIn says that the list of the CDN could not be opened.
	Addresses int  `json:"addresses" example:"2300"`
	BuiltIn   bool `json:"builtIn" example:"false"`
	// Step is search, deepen, confirm or done.
	Step string `json:"step" example:"search"`
	// Done of Total addresses were tried, Closer of ToClose of them beside one that works. Whole lists need no closer look.
	Done    int  `json:"done" example:"640"`
	Total   int  `json:"total" example:"2300"`
	Whole   bool `json:"whole" example:"true"`
	Closer  int  `json:"closer" example:"0"`
	ToClose int  `json:"toClose" example:"0"`
	// Retested counts the tries with data, Passed the addresses that got through one.
	Retested    int     `json:"retested" example:"0"`
	Passed      int     `json:"passed" example:"0"`
	Percent     float64 `json:"percent" example:"27.4"`
	SecondsLeft int     `json:"secondsLeft" example:"95"`
	Rate        int     `json:"rate" example:"18"`
	// Cells is a map of the list in up to 1400 parts, each a digit: 0 waits, 1 silent, 2 answers, 3 works, 4 worked every time.
	Cells string `json:"cells" example:"0012300"`
	// Works lead where the scan looks, Answers speak but do not lead there, Silent do not answer.
	Works   int `json:"works" example:"41"`
	Answers int `json:"answers" example:"500"`
	Silent  int `json:"silent" example:"99"`
	// Light says that some of Best were tested without data, which a filter can still stop.
	Light bool `json:"light" example:"false"`
	// Example is what one of the servers that answer but lead nowhere said.
	Example    string               `json:"example" example:""`
	Best       []cdnscan.CDNAddress `json:"best"`
	Ranges     []cdnscan.CDNRange   `json:"ranges"`
	FinishedAt int64                `json:"finishedAt" example:"1763600300"`
	Error      string               `json:"error" example:""`
	Providers  []CDNProvider        `json:"providers"`
	Targets    []CDNTarget          `json:"targets"`
}

// CDNScanRequest starts a scan. Ranges replaces the list of the provider; Domain is used without a tunnel only.
type CDNScanRequest struct {
	Provider string   `json:"provider"`
	Target   string   `json:"target"`
	Domain   string   `json:"domain"`
	Ranges   []string `json:"ranges"`
}

// cdnScans is shared by every service value.
var cdnScans struct {
	mu    sync.Mutex
	state CDNScanState
	scan  *cdnscan.Scan
	stop  context.CancelFunc
}

func cdnProviders() []CDNProvider {
	var out []CDNProvider
	for _, p := range cdnscan.Providers {
		out = append(out, CDNProvider{Id: p.ID, Name: p.Name, List: p.List, Addresses: p.Size()})
	}
	return out
}

func (s *SiteCheckService) cdnTargets() ([]CDNTarget, error) {
	tunnels, err := s.tunnels.GetAll()
	if err != nil {
		return nil, err
	}
	nodes, err := s.nodes.ListOperational()
	if err != nil {
		return nil, err
	}
	names := map[int]string{}
	places := []CDNTarget{{Key: SitePathDirect, Kind: SitePathDirect, InUse: []string{}}}
	for _, n := range nodes {
		names[n.Id] = n.Name
		if n.Enable {
			places = append(places, CDNTarget{Key: SitePathNode + ":" + strconv.Itoa(n.Id), Kind: SitePathNode, Name: n.Name, Node: n.Name, InUse: []string{}})
		}
	}
	var out []CDNTarget
	for _, t := range tunnels {
		domain := cdnDomain(t)
		if domain == "" {
			continue
		}
		target := CDNTarget{
			Key: SitePathTunnel + ":" + strconv.Itoa(t.Id), Kind: SitePathTunnel, Name: t.Name, TunnelId: t.Id, Domain: domain,
			InUse: append([]string{}, cdnAddressesOf(t)...),
		}
		if !forwarder.Dials(t) {
			target.Node, target.Elsewhere = names[t.NodeId], t.NodeId == 0
		}
		out = append(out, target)
	}
	return append(out, places...), nil
}

// CDNScan reports the scan that runs, or the last one.
func (s *SiteCheckService) CDNScan() (CDNScanState, error) {
	targets, err := s.cdnTargets()
	if err != nil {
		return CDNScanState{}, err
	}
	cdnScans.mu.Lock()
	defer cdnScans.mu.Unlock()
	st := cdnScans.state
	st.Best, st.Ranges = []cdnscan.CDNAddress{}, []cdnscan.CDNRange{}
	if cdnScans.scan != nil {
		p := cdnScans.scan.Progress()
		st.Step, st.Done, st.Total, st.Works, st.Answers, st.Silent = p.Step, p.Done, p.Total, p.Works, p.Answers, p.Silent
		st.Whole, st.Closer, st.ToClose, st.Retested, st.Passed = p.Whole, p.Closer, p.ToClose, p.Retested, p.Passed
		st.Percent, st.SecondsLeft, st.Rate, st.Cells = p.Percent, p.SecondsLeft, p.Rate, p.Cells
		st.Light, st.Example, st.Best, st.Ranges = p.Light, p.Example, p.Best, p.Ranges
	}
	st.Providers, st.Targets = cdnProviders(), targets
	return st, nil
}

// cdnChecker makes the calls of a scan on the server that would connect through what it finds.
func (s *SiteCheckService) cdnChecker(target, domain string) (check cdnscan.Checker, asked string, err error) {
	kind, ref, _ := strings.Cut(target, ":")
	request, node := runtime.CDNCheckRequest{Domain: domain}, 0
	switch kind {
	case SitePathDirect:
	case SitePathNode:
		if node, err = strconv.Atoi(ref); err != nil {
			return nil, "", fmt.Errorf("%q is not a server of this panel", target)
		}
	case SitePathTunnel:
		id, err := strconv.Atoi(ref)
		if err != nil {
			return nil, "", fmt.Errorf("%q is not a tunnel of this panel", target)
		}
		t, err := s.tunnels.get(id)
		if err != nil {
			return nil, "", err
		}
		request.Tunnel, request.Domain = t.Name, cdnDomain(*t)
		if request.Domain == "" {
			return nil, "", fmt.Errorf("tunnel %q uses no CDN domain", t.Name)
		}
		if !forwarder.Dials(*t) {
			if node = t.NodeId; node == 0 {
				return nil, "", errDialsElsewhere
			}
		}
	default:
		return nil, "", fmt.Errorf("%q cannot be scanned for", target)
	}
	call := s.CheckCDNHere
	if node > 0 {
		remote, err := s.tunnels.remoteFor(node)
		if err != nil {
			return nil, "", err
		}
		call = patiently(remote.CheckCDN)
	}
	return func(ctx context.Context, addrs []netip.Addr, load bool) ([]cdnscan.CDNCheck, error) {
		ask := request
		ask.Addrs, ask.Load = addrs, load
		return call(ctx, ask)
	}, request.Domain, nil
}

type cdnCall func(context.Context, runtime.CDNCheckRequest) ([]cdnscan.CDNCheck, error)

// patiently asks again before a scan ends over one lost call: the way to the node is often the bad one.
func patiently(call cdnCall) cdnCall {
	return func(ctx context.Context, request runtime.CDNCheckRequest) (out []cdnscan.CDNCheck, err error) {
		for try := range cdnNodeTries {
			if out, err = call(ctx, request); err == nil || errors.Is(err, runtime.ErrNodeNoCDNScan) {
				return out, err
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(try) * time.Second):
			}
		}
		return nil, err
	}
}

// StartCDNScan looks for servers of a CDN that work, one scan at a time.
func (s *SiteCheckService) StartCDNScan(request CDNScanRequest) error {
	provider, ok := cdnscan.ProviderByID(request.Provider)
	if !ok {
		return fmt.Errorf("%q is not a CDN this panel knows", request.Provider)
	}
	domain, err := cdnscan.Domain(request.Domain)
	if err != nil {
		return err
	}
	if len(request.Ranges) > maxTypedRanges {
		return fmt.Errorf("at most %d ranges can be scanned at once", maxTypedRanges)
	}
	var typed []netip.Prefix
	if len(request.Ranges) > 0 {
		if typed, err = cdnscan.ParseRanges(request.Ranges); err != nil {
			return err
		}
	}
	check, domain, err := s.cdnChecker(request.Target, domain)
	if err != nil {
		return err
	}
	cdnScans.mu.Lock()
	defer cdnScans.mu.Unlock()
	if cdnScans.state.Running {
		return errCDNScanRuns
	}
	ctx, cancel := context.WithTimeout(context.Background(), cdnScanLimit)
	cdnScans.stop, cdnScans.scan = cancel, nil
	cdnScans.state = CDNScanState{Running: true, Provider: provider.ID, Target: request.Target, Domain: domain, Step: cdnscan.StepSearch}
	go runCDNScan(ctx, cancel, provider, typed, check)
	return nil
}

func runCDNScan(ctx context.Context, cancel context.CancelFunc, provider cdnscan.Provider, ranges []netip.Prefix, check cdnscan.Checker) {
	defer cancel()
	builtIn := false
	if ranges == nil {
		var fresh bool
		ranges, fresh = provider.Ranges(ctx)
		builtIn = !fresh
	}
	scan := cdnscan.New(ranges, check)
	cdnScans.mu.Lock()
	cdnScans.scan, cdnScans.state.Addresses, cdnScans.state.BuiltIn = scan, cdnscan.Count(ranges), builtIn
	cdnScans.mu.Unlock()
	err := scan.Run(ctx)
	cdnScans.mu.Lock()
	defer cdnScans.mu.Unlock()
	st := &cdnScans.state
	st.Running, st.Paused, st.Finishing, st.FinishedAt = false, false, false, time.Now().Unix()
	switch {
	case errors.Is(err, context.Canceled):
		st.Stopped = true
	case errors.Is(err, context.DeadlineExceeded):
		st.Error = "the scan took longer than a day and was ended; what it found is kept"
	case err != nil:
		st.Error = err.Error()
	}
}

// PauseCDNScan holds the running scan where it is, or lets it go on.
func (s *SiteCheckService) PauseCDNScan(on bool) {
	cdnScans.mu.Lock()
	defer cdnScans.mu.Unlock()
	if cdnScans.state.Running && cdnScans.scan != nil {
		cdnScans.scan.Pause(on)
		cdnScans.state.Paused = on
	}
}

// FinishCDNScan ends the search of the running scan and tests what it has found.
func (s *SiteCheckService) FinishCDNScan() {
	cdnScans.mu.Lock()
	defer cdnScans.mu.Unlock()
	if cdnScans.state.Running && cdnScans.scan != nil {
		cdnScans.scan.Finish()
		cdnScans.state.Paused, cdnScans.state.Finishing = false, true
	}
}

// StopCDNScan ends the running scan and keeps what it found.
func (s *SiteCheckService) StopCDNScan() {
	cdnScans.mu.Lock()
	defer cdnScans.mu.Unlock()
	if cdnScans.stop != nil {
		cdnScans.stop()
	}
}

// UseCDNAddresses has a tunnel try these servers of its CDN first.
func (s *SiteCheckService) UseCDNAddresses(tunnelID int, addresses []string) error {
	return s.tunnels.SetCDNAddresses(tunnelID, addresses)
}

// CheckCDNHere tries servers of a CDN from this server; a managing panel asks for it too.
func (s *SiteCheckService) CheckCDNHere(ctx context.Context, request runtime.CDNCheckRequest) ([]cdnscan.CDNCheck, error) {
	if len(request.Addrs) == 0 || len(request.Addrs) > cdnscan.BatchSize {
		return nil, fmt.Errorf("between 1 and %d addresses can be tried at once", cdnscan.BatchSize)
	}
	for _, a := range request.Addrs {
		if !speedtest.Pingable(a) {
			return nil, fmt.Errorf("%s is not a public address", a)
		}
	}
	domain, err := cdnscan.Domain(request.Domain)
	if err != nil && request.Tunnel == "" {
		return nil, err
	}
	ask := func(a netip.Addr) cdnscan.CDNCheck { return cdnscan.CheckSite(ctx, a, domain, request.Load) }
	if request.Tunnel != "" {
		var t model.ServerTunnel
		if err := database.GetDB().Where("name = ?", request.Tunnel).First(&t).Error; err != nil {
			return nil, fmt.Errorf("tunnel %q is not on this server", request.Tunnel)
		}
		if cdnDomain(t) == "" || !forwarder.Dials(t) {
			return nil, fmt.Errorf("tunnel %q does not connect through a CDN from this server", request.Tunnel)
		}
		ask = func(a netip.Addr) cdnscan.CDNCheck { return probeTunnel(ctx, a, t, request.Load) }
	}
	out := make([]cdnscan.CDNCheck, len(request.Addrs))
	var wg sync.WaitGroup
	for i, a := range request.Addrs {
		wg.Go(func() { out[i] = ask(a) })
	}
	wg.Wait()
	return out, nil
}

func probeTunnel(ctx context.Context, a netip.Addr, t model.ServerTunnel, load bool) cdnscan.CDNCheck {
	p := dalan.ProbeCDN(ctx, a, cdnDomain(t), t.EngineSecret, load)
	out := cdnscan.CDNCheck{Address: a.String(), State: cdnscan.Silent, Loaded: p.Loaded}
	switch {
	case p.Err == nil:
		out.State, out.LatencyMs = cdnscan.Works, max(1, p.Took.Milliseconds())
	case p.Answers:
		out.State, out.Error = cdnscan.Answers, p.Err.Error()
	default:
		out.Error = p.Err.Error()
	}
	return out
}
