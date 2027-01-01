package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dnstunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

// scanKeeps is how many resolvers of a list a tunnel takes: twice what its engines use at once.
const scanKeeps = dnstunnel.ScanBest

var errScanRuns = errors.New("a scan is already running")

// resolverScan is a dnstunnel.Scan, or the stand-in of a test, whose resolvers live on loopback.
type resolverScan interface {
	Run(ctx context.Context) []dnstunnel.DNSResolver
	Progress() dnstunnel.ScanProgress
	Pause(on bool)
	Finish()
}

var newDNSScan = func(list *dnstunnel.Addresses, secret, domain string, pace int) resolverScan {
	return dnstunnel.NewScan(list, secret, domain, pace)
}

// scanPaces are the addresses a second of each choice. A list of a million takes 83, 17 or 6 minutes.
var scanPaces = map[string]int{"careful": 200, "normal": 1000, "fast": 3000}

// DNSScanState is how far the scan of a list of resolvers is, or how the last one ended.
type DNSScanState struct {
	TunnelId int    `json:"tunnelId" example:"7"`
	Running  bool   `json:"running" example:"true"`
	Paused   bool   `json:"paused" example:"false"`
	Pace     string `json:"pace" example:"normal"`
	// PaceRate is the addresses a second it may ask, less than the choice when the firewall table is small.
	PaceRate int `json:"paceRate" example:"1000"`
	// Finishing says that the search is over and the ones it found are measured more closely.
	Finishing bool   `json:"finishing" example:"false"`
	Done      uint64 `json:"done" example:"1200"`
	Total     uint64 `json:"total" example:"5000"`
	Repeats   uint64 `json:"repeats" example:"12"`
	// Alive answered anything, Tried of them were asked for the exit in every way, Found reached it.
	Alive       uint64  `json:"alive" example:"140"`
	Tried       uint64  `json:"tried" example:"131"`
	Found       uint64  `json:"found" example:"37"`
	Measured    int     `json:"measured" example:"0"`
	ToMeasure   int     `json:"toMeasure" example:"0"`
	Rate        int     `json:"rate" example:"980"`
	Percent     float64 `json:"percent" example:"19.2"`
	SecondsLeft int     `json:"secondsLeft" example:"21"`
	// Cells is a map of the list, a digit for each part: 0 waits, 1 silent, 2 answers, 3 reaches the exit, 4 chosen.
	Cells string                  `json:"cells" example:"32110000"`
	Best  []dnstunnel.DNSResolver `json:"best"`
	// Chosen is how many of them the tunnel took at the end.
	Chosen  int    `json:"chosen" example:"0"`
	Stopped bool   `json:"stopped" example:"false"`
	Error   string `json:"error" example:""`
}

type dnsScans struct {
	mu    sync.Mutex
	state DNSScanState
	scan  resolverScan
	stop  context.CancelFunc
}

var dnsScan = &dnsScans{}

// refresh takes over how far the running scan is; the caller holds the lock.
func (d *dnsScans) refresh() {
	if d.scan == nil {
		return
	}
	p, st := d.scan.Progress(), &d.state
	st.Done, st.Total, st.Repeats, st.Alive, st.Tried, st.Found = p.Done, p.Total, p.Repeats, p.Alive, p.Tried, p.Found
	st.Finishing, st.Measured, st.ToMeasure, st.Rate = p.Measuring, p.Measured, p.ToMeasure, p.Rate
	st.Percent, st.SecondsLeft, st.Cells, st.Best = p.Percent, p.SecondsLeft, p.Cells, p.Best
}

// DNSScan reports the scan that runs, or the last one.
func (s *TunnelService) DNSScan() DNSScanState {
	dnsScan.mu.Lock()
	defer dnsScan.mu.Unlock()
	dnsScan.refresh()
	if dnsScan.state.Best == nil {
		dnsScan.state.Best = []dnstunnel.DNSResolver{} // the page expects a list
	}
	return dnsScan.state
}

// FinishDNSScan ends the search and goes on with what it has found.
func (s *TunnelService) FinishDNSScan() {
	dnsScan.mu.Lock()
	defer dnsScan.mu.Unlock()
	if dnsScan.scan != nil {
		dnsScan.scan.Finish()
		dnsScan.state.Paused = false
	}
}

// PauseDNSScan holds the running scan where it is, or lets it go on.
func (s *TunnelService) PauseDNSScan(on bool) {
	dnsScan.mu.Lock()
	defer dnsScan.mu.Unlock()
	if dnsScan.scan != nil {
		dnsScan.scan.Pause(on)
		dnsScan.state.Paused = on
	}
}

// StopDNSScan gives the running scan up. The tunnel keeps the resolvers it had.
func (s *TunnelService) StopDNSScan() {
	dnsScan.mu.Lock()
	defer dnsScan.mu.Unlock()
	if dnsScan.scan != nil {
		dnsScan.refresh()
		dnsScan.stop()
		dnsScan.scan = nil
		dnsScan.state.Running, dnsScan.state.Paused, dnsScan.state.Stopped = false, false, true
		dnsScan.state.Rate, dnsScan.state.SecondsLeft = 0, 0
	}
}

// StartDNSScan tests every resolver of a list in the background and gives the tunnel the best of them.
func (s *TunnelService) StartDNSScan(id int, list io.Reader, pace string) error {
	t, err := s.getDNS(id)
	if err != nil {
		return err
	}
	if t.Role != model.TunnelRolePortal {
		return errors.New("resolvers are tested from the server that users connect to; start the scan in its panel")
	}
	rate, ok := scanPaces[pace]
	if !ok {
		return fmt.Errorf("%q is not a pace of a scan; use careful, normal or fast", pace)
	}
	if s.DNSScan().Running {
		return errScanRuns
	}
	addrs, err := dnstunnel.ReadAddresses(list)
	if err != nil {
		return err
	}
	domain, _ := t.Options[forwarder.DNSVayDomain].(string)
	if domain == "" {
		domain, _ = t.Options[forwarder.DNSMasterDomain].(string)
	}
	dnsScan.mu.Lock()
	defer dnsScan.mu.Unlock()
	if dnsScan.state.Running {
		return errScanRuns
	}
	rate = dnstunnel.SafePace(rate)
	ctx, stop := context.WithCancel(context.Background())
	scan := newDNSScan(addrs, t.EngineSecret, domain, rate)
	dnsScan.scan, dnsScan.stop = scan, stop
	dnsScan.state = DNSScanState{TunnelId: id, Running: true, Pace: pace, PaceRate: rate}
	go func() {
		defer stop()
		good := scan.Run(ctx)
		if ctx.Err() != nil {
			return
		}
		chosen, err := s.takeScanned(id, good)
		dnsScan.mu.Lock()
		defer dnsScan.mu.Unlock()
		if dnsScan.scan != scan {
			return
		}
		dnsScan.refresh()
		dnsScan.scan = nil
		st := &dnsScan.state
		st.Running, st.Paused, st.Finishing, st.Chosen = false, false, false, chosen
		st.Percent, st.SecondsLeft, st.Rate = 100, 0, 0
		if err != nil {
			st.Error = err.Error()
			logger.Warningf("scan of resolvers for %s: %v", t.Name, err)
		}
	}()
	return nil
}

// takeScanned stores the best of a scan. What the tunnel had from an earlier one stays when nothing was found.
func (s *TunnelService) takeScanned(id int, good []dnstunnel.DNSResolver) (int, error) {
	if len(good) == 0 {
		return 0, errors.New("none of these resolvers reaches the server abroad. Check the records of the domain and that the tunnel is on there")
	}
	t, err := s.getDNS(id)
	if err != nil {
		return 0, err
	}
	good = good[:min(len(good), scanKeeps)]
	settings := t.DNSOrDefault()
	settings.Scanned = make([]string, len(good))
	for i, r := range good {
		settings.Scanned[i] = r.Addr
	}
	if _, err := s.EditDNS(id, DNSEdit{Engine: t.Transport, Inbounds: t.RouteInbounds, Settings: settings}); err != nil {
		return 0, fmt.Errorf("%d good resolvers were found but could not be stored: %w", len(good), err)
	}
	return len(good), nil
}
