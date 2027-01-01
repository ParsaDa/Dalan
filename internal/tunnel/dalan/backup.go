package dalan

import (
	"context"
	"time"
)

const (
	// downAfter is how long nothing may pass before the users of a tunnel go to its backup.
	downAfter  = 3 * time.Second
	routeCheck = 50 * time.Millisecond
)

// carrying says whether data passes to the other end now.
func (t *tunnel) carrying() bool {
	s := t.session(0)
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed && s.level < ranks
}

func (t *tunnel) down() bool {
	now := time.Now()
	if t.carrying() {
		t.upAt.Store(now.UnixNano())
		return false
	}
	return now.Sub(time.Unix(0, t.upAt.Load())) > downAfter
}

// watchUp keeps the time the tunnel last carried data.
func (t *tunnel) watchUp(ctx context.Context) {
	tick := time.NewTicker(downAfter / 6)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			t.down()
		}
	}
}

// backup finds the first backup that is up and delivers to the same place as a forward of this tunnel.
func (t *tunnel) backup(forward uint16) (by *tunnel, index uint16) {
	own := t.cfg.Forwards[forward]
	if own.Target == "" {
		return nil, 0
	}
	for _, name := range *t.backups.Load() {
		other := t.peer(name)
		if other == nil || other == t || !other.cfg.Entry || !other.carrying() {
			continue
		}
		for i, f := range other.cfg.Forwards {
			if f.Target == own.Target && f.UDP == own.UDP {
				return other, uint16(i)
			}
		}
	}
	return nil, 0
}

// route gives the session a new connection goes over and the number its forward has there: this tunnel's own,
// or a backup's once this one is down. It is nil when none came up in time.
func (t *tunnel) route(forward uint16) (*Session, uint16) {
	if len(*t.backups.Load()) == 0 {
		return t.session(targetWait), forward
	}
	for end := time.Now().Add(targetWait); time.Now().Before(end) && t.ctx.Err() == nil; time.Sleep(routeCheck) {
		if t.carrying() {
			return t.session(0), forward
		}
		if !t.down() {
			continue
		}
		if by, index := t.backup(forward); by != nil {
			if s := by.session(0); s != nil {
				return s, index
			}
		}
	}
	return t.session(0), forward
}
