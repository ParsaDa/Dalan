package service

import (
	"fmt"
	"slices"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/tunnelroute"
)

const (
	// standInAfter is how long a tunnel has to be down before a backup takes its users, and standBackAfter how
	// long it has to be up again before they return. Each move drops the connections that are open.
	standInAfter   = 10 * time.Second
	standBackAfter = 30 * time.Second
)

// standInTable remembers which tunnels are down and which backup carries their users.
type standInTable struct {
	mu     sync.Mutex
	health map[int]health
	by     map[int]int
}

// health is whether a tunnel is up and since when.
type health struct {
	up    bool
	since time.Time
}

var standIns = &standInTable{}

func (s *standInTable) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.health, s.by = nil, nil
}

// over gives tunnels as Xray has to reach them now, with the backup of each one that is down.
func (s *standInTable) over(tunnels []model.ServerTunnel) []model.ServerTunnel {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.by) == 0 {
		return tunnels
	}
	out := slices.Clone(tunnels)
	for i := range out {
		id, ok := s.by[out[i].Id]
		if !ok {
			continue
		}
		if at := slices.IndexFunc(tunnels, func(t model.ServerTunnel) bool { return t.Id == id }); at >= 0 && tunnelroute.Routable(tunnels[at]) {
			out[i].StandIn = &tunnels[at]
		}
	}
	return out
}

func (s *standInTable) of(id int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.by[id]
}

// record notes the health of every tunnel and says which ones changed their stand-in.
func (s *standInTable) record(tunnels []model.ServerTunnel, up map[int]bool, now time.Time) (changed []model.ServerTunnel) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := map[int]health{}
	for id, isUp := range up {
		h, known := s.health[id]
		if !known || h.up != isUp {
			h = health{isUp, now}
		}
		next[id] = h
	}
	s.health = next
	by := map[int]int{}
	for _, t := range tunnels {
		h, known := next[t.Id]
		if !known || len(t.Backups) == 0 {
			continue
		}
		current := s.by[t.Id]
		settled := now.Sub(h.since)
		switch {
		case h.up && (current == 0 || settled >= standBackAfter), !h.up && current == 0 && settled < standInAfter:
			continue
		case current != 0 && slices.Contains(t.Backups, current) && (next[current].up || now.Sub(next[current].since) < standInAfter):
			by[t.Id] = current
			continue
		case h.up: // its backup is gone or no longer listed, so it need not wait to return
			continue
		}
		if i := slices.IndexFunc(t.Backups, func(id int) bool { return next[id].up }); i >= 0 {
			by[t.Id] = t.Backups[i]
		}
	}
	for _, t := range tunnels {
		if by[t.Id] != s.by[t.Id] {
			changed = append(changed, t)
		}
	}
	s.by = by
	return changed
}

// FollowBackups sends the users of every Dalan tunnel that is down over its first backup that is up, and back,
// and inbounds over DNS while their usual tunnel is down.
func (s *TunnelService) FollowBackups() error { return s.followBackups(time.Now()) }

func (s *TunnelService) followBackups(now time.Time) error {
	tunnels, err := s.GetAll()
	if err != nil {
		return err
	}
	moved := s.followDalanBackups(tunnels, now)
	if s.followDNS(tunnels, now) || moved {
		s.xrayService.ReconcileNow()
	}
	return nil
}

func (s *TunnelService) followDalanBackups(tunnels []model.ServerTunnel, now time.Time) (moved bool) {
	if !slices.ContainsFunc(tunnels, func(t model.ServerTunnel) bool { return len(t.Backups) > 0 }) {
		standIns.reset()
		return false
	}
	up := map[int]bool{}
	for _, t := range tunnels {
		if t.Engine == model.TunnelEngineDalan && tunnelroute.Routable(t) {
			up[t.Id] = dalanUp(t)
		}
	}
	changed := standIns.record(tunnels, up, now)
	for _, t := range changed {
		if name := standInName(tunnels, t.Id); name != "" {
			logger.Infof("tunnel %s is down: its users go through %s", t.Name, name)
		} else {
			logger.Infof("tunnel %s carries its own users again", t.Name)
		}
	}
	return len(changed) > 0
}

// dalanUp says whether both directions of a tunnel have a way, and whether requests through it still get out.
func dalanUp(t model.ServerTunnel) bool {
	st, err := dalan.ReadStatus(forwarder.DalanStatusFile(forwarderEngines[t.Engine].Dir, t.FileName()))
	if err != nil || st.Sending == "" || st.Receiving == "" {
		return false
	}
	check := tunnelWatch.Get(t.Id)
	return check == nil || !check.Down
}

// standInName is the tunnel that carries the users of tunnel id now, empty when it carries them itself.
func standInName(tunnels []model.ServerTunnel, id int) string {
	by := standIns.of(id)
	for _, t := range tunnels {
		if by != 0 && t.Id == by {
			return t.Name
		}
	}
	return ""
}

// checkBackups refuses a list that names something other than different Dalan entry tunnels of this server.
func (s *TunnelService) checkBackups(t model.ServerTunnel) error {
	if len(t.Backups) > 0 && (t.Engine != model.TunnelEngineDalan || t.Role != model.TunnelRolePortal) {
		return fmt.Errorf("only the entry end of a Dalan Tunnel can have backups")
	}
	for i, id := range t.Backups {
		if id == t.Id {
			return fmt.Errorf("tunnel %q cannot be the backup of itself", t.Name)
		}
		if slices.Contains(t.Backups[:i], id) {
			return fmt.Errorf("backup %d is listed twice", id)
		}
		other, err := s.get(id)
		if err != nil {
			return err
		}
		if other.Engine != model.TunnelEngineDalan || other.Role != model.TunnelRolePortal {
			return fmt.Errorf("tunnel %q cannot be a backup: it has to be the entry end of a Dalan Tunnel", other.Name)
		}
	}
	return nil
}

// deleteTunnelRow removes a tunnel and its place among the backups of others.
func deleteTunnelRow(id int) error {
	return database.GetDB().Transaction(func(tx *gorm.DB) error {
		tunnels, err := listTunnels(tx)
		if err != nil {
			return err
		}
		for _, t := range tunnels {
			if !slices.Contains(t.Backups, id) {
				continue
			}
			t.Backups = slices.DeleteFunc(t.Backups, func(b int) bool { return b == id })
			if err := tx.Save(&t).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&model.ServerTunnel{}, id).Error
	})
}
