package tunnel

import (
	"sync"
	"time"
)

const (
	// RealNoAnswer means nothing comes back through the tunnel, whatever its engine says.
	RealNoAnswer = "noAnswer"
	// RealNoInternet means the other server answers but no site opens from there.
	RealNoInternet = "noInternet"

	// missesUntilDown keeps one lost request from raising an alert.
	missesUntilDown = 2
)

// ProbeURLs are asked in order; the second is for an exit where the first is blocked.
var ProbeURLs = []string{DefaultProbeURL, "https://www.gstatic.com/generate_204"}

// RealCheck is a real request to the internet through a tunnel, and how long it has been failing.
type RealCheck struct {
	OK        bool   `json:"ok" example:"true"`
	CheckedAt int64  `json:"checkedAt" example:"1763600000"`
	LatencyMs int64  `json:"latencyMs" example:"182"`
	ExitIP    string `json:"exitIp" example:"203.0.113.77"`
	ExitLoc   string `json:"exitLoc" example:"DE"`
	// Reason is noAnswer or noInternet when the request failed.
	Reason string `json:"reason" example:""`
	Error  string `json:"error" example:""`
	// Down turns true after two failed requests in a row; DownSince is when the first of them failed.
	Down      bool  `json:"down" example:"false"`
	DownSince int64 `json:"downSince" example:"0"`
}

// CheckReal sends the request over dial; answers says whether the other end still replies when no site opened.
func CheckReal(dial DialFunc, answers func() bool, urls []string, timeout time.Duration) RealCheck {
	var last Status
	for _, url := range urls {
		last = ProbeDial(dial, url, timeout)
		if last.Connected {
			return RealCheck{OK: true, LatencyMs: last.LatencyMs, ExitIP: last.ExitIP, ExitLoc: last.ExitLoc}
		}
	}
	reason := RealNoAnswer
	if answers() {
		reason = RealNoInternet
	}
	return RealCheck{Reason: reason, Error: last.Error}
}

// Change is what a check turned: nothing, a tunnel that stopped carrying, or one that carries again.
type Change int

const (
	Unchanged Change = iota
	WentDown
	CameBack
)

type watched struct {
	last       RealCheck
	misses     int
	worked     bool
	announced  bool
	firstMissT int64
}

// Watch remembers the last real check of every tunnel, in memory.
type Watch struct {
	mu   sync.Mutex
	byID map[int]*watched
}

func NewWatch() *Watch { return &Watch{byID: map[int]*watched{}} }

// Record stores a check. A tunnel that never worked since the panel started turns Down without a Change, so
// one whose other end is not set up yet sends no notice.
func (w *Watch) Record(id int, check RealCheck, now time.Time) (RealCheck, Change) {
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.byID[id]
	if st == nil {
		st = &watched{}
		w.byID[id] = st
	}
	check.CheckedAt = now.Unix()
	change := Unchanged
	if check.OK {
		if st.announced {
			change = CameBack
		}
		*st = watched{worked: true}
	} else {
		if st.misses == 0 {
			st.firstMissT = check.CheckedAt
		}
		st.misses++
		if st.misses >= missesUntilDown {
			check.Down, check.DownSince = true, st.firstMissT
			if st.worked && !st.announced {
				st.announced = true
				change = WentDown
			}
		}
	}
	st.last = check
	return check, change
}

// Get returns the last check of a tunnel, or nil before the first one.
func (w *Watch) Get(id int) *RealCheck {
	w.mu.Lock()
	defer w.mu.Unlock()
	st := w.byID[id]
	if st == nil || st.last.CheckedAt == 0 {
		return nil
	}
	last := st.last
	return &last
}

// Keep forgets every tunnel that is not in ids, so one that was disabled or deleted stops counting as down.
func (w *Watch) Keep(ids map[int]bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for id := range w.byID {
		if !ids[id] {
			delete(w.byID, id)
		}
	}
}
