package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
)

const (
	speedtestHistoryKey       = "speedtestHistory"
	tunnelSpeedtestHistoryKey = "tunnelSpeedtestHistory"
	speedtestHistoryLimit     = 20
	speedtestRunTimeout       = 2 * time.Minute
	reverseSpeedtestPrefix    = "reverse:"
)

// ErrSpeedtestRunning is returned by Start while the same target is already being tested or waits its turn.
var ErrSpeedtestRunning = errors.New("a speed test is already running")

// SpeedtestTarget is what a run measures; it is also the key its history is stored under.
type SpeedtestTarget string

// ServerSpeedtest is this server's own connection to speedtest.net.
const ServerSpeedtest SpeedtestTarget = "server"

// TunnelSpeedtest is the link of an entry tunnel to its exit server.
func TunnelSpeedtest(id int) SpeedtestTarget { return SpeedtestTarget(strconv.Itoa(id)) }

// ReverseSpeedtest is the link of a reverse tunnel made with a config to its bridge.
func ReverseSpeedtest(tag string) SpeedtestTarget {
	return SpeedtestTarget(reverseSpeedtestPrefix + tag)
}

// SpeedtestStatus is what the panel polls: a place in the queue, live progress while Running, then the
// Result, the Error, or both when a later phase failed.
type SpeedtestStatus struct {
	Running   bool                       `json:"running" example:"false"`
	Queued    bool                       `json:"queued" example:"false"`
	Phase     speedtest.SpeedtestPhase   `json:"phase" example:""`
	Progress  float64                    `json:"progress" example:"0"`
	Mbps      float64                    `json:"mbps" example:"0"`
	PingMs    float64                    `json:"pingMs" example:"0"`
	Server    speedtest.SpeedtestServer  `json:"server"`
	DownMbps  float64                    `json:"downMbps" example:"0"`
	Bytes     int64                      `json:"bytes" example:"0"`
	Result    *speedtest.SpeedtestResult `json:"result"`
	Error     string                     `json:"error" example:""`
	ErrorCode speedtest.SpeedtestCode    `json:"errorCode" example:""`
}

// SpeedtestOverview is one target as a list shows it: its last result and whether a test of it is under way.
type SpeedtestOverview struct {
	Target  string                     `json:"target" example:"7"`
	Running bool                       `json:"running" example:"false"`
	Queued  bool                       `json:"queued" example:"false"`
	Last    *speedtest.SpeedtestResult `json:"last"`
}

type speedtestJob struct {
	target SpeedtestTarget
	ctx    context.Context
	cancel context.CancelFunc
}

// SpeedtestService runs one speed test at a time, since two would share the line and both read low. The others
// wait in line, and the recent results are kept.
type SpeedtestService struct {
	run            func(ctx context.Context, target SpeedtestTarget, emit func(speedtest.Update)) (speedtest.SpeedtestResult, error)
	check          func(target SpeedtestTarget) error
	settingService SettingService

	mu sync.Mutex
	// jobs is the queue; the first one is running.
	jobs   []*speedtestJob
	status map[SpeedtestTarget]SpeedtestStatus

	// historyMu makes a change of the stored history one step.
	historyMu sync.Mutex
}

var (
	sharedSpeedtest     *SpeedtestService
	sharedSpeedtestOnce sync.Once
)

// NewSpeedtestService returns the one service every controller shares, so there is a single queue.
func NewSpeedtestService() *SpeedtestService {
	sharedSpeedtestOnce.Do(func() {
		sharedSpeedtest = &SpeedtestService{
			check: func(target SpeedtestTarget) error { _, err := speedtestConfig(target); return err },
			run: func(ctx context.Context, target SpeedtestTarget, emit func(speedtest.Update)) (speedtest.SpeedtestResult, error) {
				cfg, err := speedtestConfig(target)
				if err != nil {
					return speedtest.SpeedtestResult{}, err
				}
				return speedtest.Run(ctx, cfg, emit)
			},
		}
	})
	return sharedSpeedtest
}

func speedtestConfig(target SpeedtestTarget) (cfg speedtest.Config, err error) {
	cfg = speedtest.DefaultConfig()
	if target == ServerSpeedtest {
		return cfg, nil
	}
	var tunnels TunnelService
	if tag, ok := strings.CutPrefix(string(target), reverseSpeedtestPrefix); ok {
		cfg.Dial, cfg.LinkAddr, err = tunnels.SpeedtestReverse(tag)
		return cfg, err
	}
	id, err := strconv.Atoi(string(target))
	if err != nil {
		return cfg, err
	}
	cfg.Dial, cfg.LinkAddr, err = tunnels.SpeedtestLink(id)
	return cfg, err
}

// Start begins a run in the background, or puts it in line behind the ones already asked for.
func (s *SpeedtestService) Start(target SpeedtestTarget) error {
	if s.check != nil {
		if err := s.check(target); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.jobs, func(j *speedtestJob) bool { return j.target == target }) {
		return ErrSpeedtestRunning
	}
	if s.status == nil {
		s.status = map[SpeedtestTarget]SpeedtestStatus{}
	}
	job := &speedtestJob{target: target}
	job.ctx, job.cancel = context.WithCancel(context.Background())
	s.jobs = append(s.jobs, job)
	if len(s.jobs) > 1 {
		s.status[target] = SpeedtestStatus{Queued: true}
		return nil
	}
	s.status[target] = firstStatus(target)
	go s.work(job)
	return nil
}

func firstStatus(target SpeedtestTarget) SpeedtestStatus {
	if target == ServerSpeedtest {
		return SpeedtestStatus{Running: true, Phase: speedtest.PhaseServers}
	}
	return SpeedtestStatus{Running: true, Phase: speedtest.PhaseConnect}
}

// Stop ends the run of a target, or takes it out of the queue; it does nothing when there is none.
func (s *SpeedtestService) Stop(target SpeedtestTarget) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.jobs, func(j *speedtestJob) bool { return j.target == target })
	if i < 0 {
		return
	}
	s.jobs[i].cancel()
	if i > 0 {
		s.jobs = slices.Delete(s.jobs, i, i+1)
		delete(s.status, target)
	}
}

// work runs job and then every one that waits behind it.
func (s *SpeedtestService) work(job *speedtestJob) {
	for job != nil {
		s.execute(job)
		s.mu.Lock()
		s.jobs = s.jobs[1:]
		job = nil
		if len(s.jobs) > 0 {
			job = s.jobs[0]
			s.status[job.target] = firstStatus(job.target)
		}
		s.mu.Unlock()
	}
}

func (s *SpeedtestService) execute(job *speedtestJob) {
	defer job.cancel()
	ctx, cancel := context.WithTimeout(job.ctx, speedtestRunTimeout)
	defer cancel()
	res, err := s.run(ctx, job.target, func(u speedtest.Update) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.status[job.target] = follow(s.status[job.target], u)
	})
	done := SpeedtestStatus{}
	if err != nil {
		done.Error, done.ErrorCode = err.Error(), speedtest.CodeOf(err)
	} else if herr := s.remember(job.target, res); herr != nil {
		logger.Warning("speedtest: could not save the result to history:", herr)
	}
	if err == nil || res.PingMs > 0 {
		done.Result = &res
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status[job.target] = done
}

func follow(st SpeedtestStatus, u speedtest.Update) SpeedtestStatus {
	if u.Phase != st.Phase {
		st.Phase, st.Progress, st.Mbps = u.Phase, 0, 0
	}
	if u.Progress > 0 {
		st.Progress, st.Mbps = u.Progress, u.Mbps
	}
	if u.PingMs > 0 {
		st.PingMs = u.PingMs
	}
	if u.Server.ID != "" {
		st.Server = u.Server
	}
	if u.DownMbps > 0 {
		st.DownMbps = u.DownMbps
	}
	st.Bytes = max(st.Bytes, u.Bytes)
	return st
}

// Status returns a snapshot of one target that is safe to hold while a run goes on.
func (s *SpeedtestService) Status(target SpeedtestTarget) SpeedtestStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.status[target]
	if st.Result != nil {
		r := *st.Result
		st.Result = &r
	}
	return st
}

// Overview lists every tunnel that has a result, runs or waits.
func (s *SpeedtestService) Overview() ([]SpeedtestOverview, error) {
	all, err := s.tunnelHistory()
	if err != nil {
		return nil, err
	}
	byTarget := map[string]*SpeedtestOverview{}
	for target, list := range all {
		if len(list) > 0 {
			byTarget[target] = &SpeedtestOverview{Target: target, Last: &list[0]}
		}
	}
	s.mu.Lock()
	for i, j := range s.jobs {
		target := string(j.target)
		if byTarget[target] == nil {
			byTarget[target] = &SpeedtestOverview{Target: target}
		}
		byTarget[target].Running, byTarget[target].Queued = i == 0, i > 0
	}
	s.mu.Unlock()
	out := make([]SpeedtestOverview, 0, len(byTarget))
	for _, o := range byTarget {
		out = append(out, *o)
	}
	slices.SortFunc(out, func(a, b SpeedtestOverview) int { return strings.Compare(a.Target, b.Target) })
	return out, nil
}

// History returns the saved results of one target, newest first.
func (s *SpeedtestService) History(target SpeedtestTarget) ([]speedtest.SpeedtestResult, error) {
	list := []speedtest.SpeedtestResult{}
	if target == ServerSpeedtest {
		raw, err := s.settingService.getString(speedtestHistoryKey)
		if err != nil || raw == "" {
			return list, err
		}
		err = json.Unmarshal([]byte(raw), &list)
		return list, err
	}
	all, err := s.tunnelHistory()
	if err != nil {
		return nil, err
	}
	return append(list, all[string(target)]...), nil
}

// tunnelHistory reads the lists of every tunnel, by target; this server's own list is stored apart.
func (s *SpeedtestService) tunnelHistory() (map[string][]speedtest.SpeedtestResult, error) {
	all := map[string][]speedtest.SpeedtestResult{}
	raw, err := s.settingService.getString(tunnelSpeedtestHistoryKey)
	if err != nil || raw == "" {
		return all, err
	}
	err = json.Unmarshal([]byte(raw), &all)
	return all, err
}

func (s *SpeedtestService) remember(target SpeedtestTarget, res speedtest.SpeedtestResult) error {
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	list, err := s.History(target)
	if err != nil {
		return err
	}
	list = slices.Insert(list, 0, res)
	list = list[:min(len(list), speedtestHistoryLimit)]
	if target == ServerSpeedtest {
		return s.store(speedtestHistoryKey, list)
	}
	all, err := s.tunnelHistory()
	if err != nil {
		return err
	}
	all[string(target)] = list
	return s.store(tunnelSpeedtestHistoryKey, all)
}

// Forget drops everything known about a deleted tunnel, since a new one can get the same id.
func (s *SpeedtestService) Forget(target SpeedtestTarget) {
	s.Stop(target)
	s.mu.Lock()
	delete(s.status, target)
	s.mu.Unlock()
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	all, err := s.tunnelHistory()
	if err != nil {
		logger.Warning("speedtest: could not read the history of a deleted tunnel:", err)
		return
	}
	if _, ok := all[string(target)]; !ok {
		return
	}
	delete(all, string(target))
	if err := s.store(tunnelSpeedtestHistoryKey, all); err != nil {
		logger.Warning("speedtest: could not drop the history of a deleted tunnel:", err)
	}
}

func (s *SpeedtestService) store(key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.settingService.setString(key, string(raw))
}
