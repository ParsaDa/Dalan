package service

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dnstunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

// scanKeeps is how many resolvers of a list a tunnel takes: twice what its engines use at once.
const scanKeeps = 64

// dnsScanner is replaced by tests, whose resolvers live on loopback.
var dnsScanner = dnstunnel.Scan

// DNSScanState is how far the scan of a list of resolvers is.
type DNSScanState struct {
	TunnelId int  `json:"tunnelId" example:"7"`
	Running  bool `json:"running" example:"true"`
	// Finishing says that the search is over and the ones it found are measured more closely.
	Finishing bool `json:"finishing" example:"false"`
	Done      int  `json:"done" example:"1200"`
	Total     int  `json:"total" example:"5000"`
	Found     int  `json:"found" example:"37"`
	// Chosen is how many of them the tunnel took at the end.
	Chosen int    `json:"chosen" example:"0"`
	Error  string `json:"error" example:""`
}

type dnsScans struct {
	mu     sync.Mutex
	state  DNSScanState
	enough func()
}

var dnsScan = &dnsScans{}

func (d *dnsScans) change(f func(s *DNSScanState)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f(&d.state)
}

// DNSScan reports the scan that runs, or the last one.
func (s *TunnelService) DNSScan() DNSScanState {
	dnsScan.mu.Lock()
	defer dnsScan.mu.Unlock()
	return dnsScan.state
}

// FinishDNSScan ends the search and goes on with what it has found.
func (s *TunnelService) FinishDNSScan() {
	dnsScan.mu.Lock()
	defer dnsScan.mu.Unlock()
	if dnsScan.enough != nil {
		dnsScan.enough()
	}
}

// StartDNSScan tests every resolver of a list in the background and gives the tunnel the best of them.
func (s *TunnelService) StartDNSScan(id int, list string) error {
	t, err := s.getDNS(id)
	if err != nil {
		return err
	}
	if t.Role != model.TunnelRolePortal {
		return errors.New("resolvers are tested from the server that users connect to; start the scan in its panel")
	}
	addrs, err := dnstunnel.ReadResolvers(list)
	if err != nil {
		return err
	}
	domain, _ := t.Options[forwarder.DNSVayDomain].(string)
	if domain == "" {
		domain, _ = t.Options[forwarder.DNSMasterDomain].(string)
	}
	enough := make(chan struct{})
	dnsScan.mu.Lock()
	defer dnsScan.mu.Unlock()
	if dnsScan.state.Running {
		return errors.New("a scan is already running")
	}
	dnsScan.state = DNSScanState{TunnelId: id, Running: true, Total: len(addrs)}
	dnsScan.enough = sync.OnceFunc(func() { close(enough) })
	go func() {
		good := dnsScanner(context.Background(), addrs, t.EngineSecret, domain, enough, func(p dnstunnel.ScanProgress) {
			dnsScan.change(func(st *DNSScanState) {
				st.Done, st.Found = p.Done, p.Found
				select {
				case <-enough:
					st.Finishing = true
				default:
					st.Finishing = p.Done == p.Total
				}
			})
		})
		chosen, err := s.takeScanned(id, good)
		dnsScan.change(func(st *DNSScanState) {
			st.Running, st.Finishing, st.Chosen = false, false, chosen
			if err != nil {
				st.Error = err.Error()
			}
		})
		if err != nil {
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
