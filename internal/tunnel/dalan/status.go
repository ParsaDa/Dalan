package dalan

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"
)

const (
	statusEvery = 2 * time.Second
	statusFresh = 10 * time.Second
)

// States of a way through, as the panel's card names them.
const (
	WayInUse   = "inUse"   // carries users' data in at least one direction
	WayReady   = "ready"   // passes data and waits
	WayTesting = "testing" // failed before and has to prove itself
	WayStalled = "stalled" // connected, but nothing arrives
	WayClosed  = "closed"  // not connected
)

// DalanWay is one way through and how it is doing.
type DalanWay struct {
	Way         string `json:"way" example:"https"`
	State       string `json:"state" example:"inUse"`
	Connections int    `json:"connections" example:"8"`
	LatencyMs   int64  `json:"latencyMs" example:"92"`
	// Error is why a closed way does not open, as far as this server can tell.
	Error string `json:"error" example:""`
}

// DalanSwitch is the last time one direction changed its way.
type DalanSwitch struct {
	At   int64  `json:"at" example:"1766966400"`
	From string `json:"from" example:"https"`
	To   string `json:"to" example:"udp"`
	// Sending is true when it was the direction that leaves this server.
	Sending bool `json:"sending" example:"true"`
}

// DalanStatus is what the process of a tunnel says about itself. Sending and Receiving name the way each
// direction uses, empty while there is none.
type DalanStatus struct {
	At        int64        `json:"at" example:"1766966400"`
	Sending   string       `json:"sending" example:"https"`
	Receiving string       `json:"receiving" example:"udp"`
	Ways      []DalanWay   `json:"ways"`
	Switch    *DalanSwitch `json:"switch,omitempty"`
	// Smart is true when the tunnel learns the limit of the line; LimitKB is what it found, 0 when there is none.
	Smart   bool  `json:"smart" example:"true"`
	LimitKB int64 `json:"limitKB" example:"5120"`
	// OwnCertificate is true when this end listens with a certificate Dalan made, which is no real disguise.
	OwnCertificate bool `json:"ownCertificate" example:"false"`
	// Problem is why the tunnel cannot start here, such as a port another program holds; it is tried again.
	Problem string `json:"problem" example:""`
	// Test is the last test of every way that somebody asked for, absent before the first one.
	Test *DalanTest `json:"test,omitempty"`
}

var wayNames = [ranks]string{pathHTTPS, pathBack, pathBackup, pathCDN, pathUDP, pathRaw, pathPing, pathPingBack}

func wayName(rank int) string {
	if rank < 0 || rank >= ranks {
		return ""
	}
	return wayNames[rank]
}

// used remembers the ways of one direction: the last one and the best so far.
type used struct{ last, best int }

// moved records that a direction changed its way. A way better than any before it is no change: at the start
// the ways connect one after the other.
func (s *Session) moved(sending bool, to int) {
	u := &s.used[0]
	if !sending {
		u = &s.used[1]
	}
	if to == ranks || to == u.last {
		return
	}
	if to >= u.best {
		s.switched = &DalanSwitch{At: time.Now().Unix(), From: wayName(u.last), To: wayName(to), Sending: sending}
	}
	u.last, u.best = to, min(to, u.best)
}

// Ways describes the session for the status file.
func (s *Session) Ways(uses func(string) bool) DalanStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := DalanStatus{Sending: wayName(s.level), Receiving: wayName(s.peerLevel), Switch: s.switched, Smart: s.smart, LimitKB: s.limitKB()}
	for rank, name := range wayNames {
		if !uses(name) {
			continue
		}
		w := DalanWay{Way: name, State: WayClosed}
		passing, proven := false, false
		for _, p := range s.paths {
			if p.rank != rank || p.retired || p.probe {
				continue
			}
			w.Connections++
			if ms := p.rtt.Milliseconds(); p.passes() {
				if passing = true; w.LatencyMs == 0 || ms < w.LatencyMs {
					w.LatencyMs = ms
				}
			}
			proven = proven || p.passes() && !p.trial
		}
		switch {
		case w.Connections == 0:
		case rank == s.level || rank == s.peerLevel:
			w.State = WayInUse
		case proven:
			w.State = WayReady
		case passing:
			w.State = WayTesting
		default:
			w.State = WayStalled
		}
		st.Ways = append(st.Ways, w)
	}
	return st
}

func (t *tunnel) report(ctx context.Context) {
	tick := time.NewTicker(askedEvery)
	defer tick.Stop()
	defer os.Remove(t.cfg.Status)
	_ = os.Remove(askFile(t.cfg.Status))
	for n := 0; ; n++ {
		asked := os.Remove(askFile(t.cfg.Status)) == nil
		if asked {
			t.startTest()
		}
		if test := t.tests.now(); !asked && n%int(statusEvery/askedEvery) != 0 && (test == nil || !test.Running) {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			continue
		}
		s := t.session(0)
		if s == nil { // not connected yet, or no longer
			s = &Session{level: ranks, peerLevel: ranks, smart: t.cfg.Smart}
		}
		st := s.Ways(t.cfg.uses)
		st.At, st.OwnCertificate, st.Test = time.Now().Unix(), t.cfg.OwnCertificate, t.tests.now()
		for i, w := range st.Ways {
			if w.State == WayClosed {
				st.Ways[i].Error = t.failure(w.Way)
				if w.Way == pathHTTPS && !t.cfg.uses(pathCDN) || w.Way == pathCDN {
					st.Ways[i].Error = cmp.Or(st.Ways[i].Error, t.unanswered())
				}
			}
		}
		writeStatus(t.cfg.Status, st)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func writeStatus(path string, st DalanStatus) {
	if b, err := json.Marshal(st); err == nil && os.WriteFile(path+".new", b, 0o600) == nil {
		_ = os.Rename(path+".new", path)
	}
}

var errOldStatus = errors.New("the tunnel has not reported lately")

// ReadStatus reads the status file of a running tunnel and refuses one that is no longer written.
func ReadStatus(path string) (*DalanStatus, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var st DalanStatus
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	if time.Since(time.Unix(st.At, 0)) > statusFresh {
		return nil, errOldStatus
	}
	return &st, nil
}
