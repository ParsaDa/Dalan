package service

import (
	"errors"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/tunnelroute"
)

const (
	realCheckTimeout  = 8 * time.Second
	realCheckParallel = 8
)

var tunnelWatch = tunnel.NewWatch()

// realProbeURLs is a variable so tests can answer the request themselves.
var realProbeURLs = tunnel.ProbeURLs

// TunnelChange is a tunnel that stopped carrying traffic, or carries it again.
type TunnelChange struct {
	Tunnel model.ServerTunnel
	Check  tunnel.RealCheck
	Up     bool
}

// CheckTunnels sends a real request through every enabled entry tunnel and returns the ones that changed.
func (s *TunnelService) CheckTunnels() ([]TunnelChange, error) {
	tunnels, err := s.GetAll()
	if err != nil {
		return nil, err
	}
	keep := map[int]bool{}
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		changes []TunnelChange
	)
	slots := make(chan struct{}, realCheckParallel)
	for _, t := range tunnels {
		if !tunnelroute.Routable(t) {
			continue
		}
		keep[t.Id] = true
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			check, change := checkTunnel(t)
			if change == tunnel.Unchanged {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			changes = append(changes, TunnelChange{Tunnel: t, Check: check, Up: change == tunnel.CameBack})
		})
	}
	wg.Wait()
	tunnelWatch.Keep(keep)
	return changes, nil
}

func checkTunnel(t model.ServerTunnel) (tunnel.RealCheck, tunnel.Change) {
	answers := func() bool {
		addr, _ := tunnelroute.RelayEndpoints(t)
		_, ok := forwarder.RelayRTT(addr, forwarderStatusTimeout)
		return ok
	}
	check := tunnel.CheckReal(tunnelroute.RelayDial(t), answers, realProbeURLs, realCheckTimeout)
	return tunnelWatch.Record(t.Id, check, time.Now())
}

// CheckNow sends the request through one tunnel at once, for the button on its card.
func (s *TunnelService) CheckNow(id int) (*tunnel.RealCheck, error) {
	t, err := s.get(id)
	if err != nil {
		return nil, err
	}
	if !tunnelroute.Routable(*t) {
		return nil, errors.New("only an enabled tunnel can be tested, and only from its entry end")
	}
	check, _ := checkTunnel(*t)
	return &check, nil
}

// DownTunnels lists the enabled entry tunnels whose last two real requests failed.
func (s *TunnelService) DownTunnels() ([]TunnelChange, error) {
	tunnels, err := s.GetAll()
	if err != nil {
		return nil, err
	}
	down := []TunnelChange{}
	for _, t := range tunnels {
		if !tunnelroute.Routable(t) {
			continue
		}
		if check := tunnelWatch.Get(t.Id); check != nil && check.Down {
			down = append(down, TunnelChange{Tunnel: t, Check: *check})
		}
	}
	return down, nil
}
