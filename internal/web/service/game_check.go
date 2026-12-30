package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
	"github.com/mhsanaei/3x-ui/v3/internal/gametest"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/sitecheck"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
	"github.com/mhsanaei/3x-ui/v3/internal/web/runtime"
)

const (
	gameTestLastKey = "gameTestLast"

	// GameTargetNearest lets every path test the match server closest to it, which is what the game picks.
	GameTargetNearest = "nearest"

	gameTestTimeout = gametest.Length + 90*time.Second
	gameFindEchoes  = 3
	gameNodeFinders = 4
	gameNodeChunk   = 200
	gameMaxAddrs    = 16
)

// ErrGameTestRunning is returned by StartGame while a game test is already under way.
var ErrGameTestRunning = errors.New("a game test is already running")

// GamePlace is the ping of one path to the match servers of one country.
type GamePlace struct {
	Id     string  `json:"id" example:"codm-de"`
	Name   string  `json:"name" example:"CODM Germany"`
	PingMs float64 `json:"pingMs" example:"54.2"`
}

// GameTestColumn is one path of a game test.
type GameTestColumn struct {
	SiteCheckPath
	gametest.Summary
	// Target is the match server tested over this path and Host the address of it that answered.
	Target string `json:"target" example:"codm-de"`
	Host   string `json:"host" example:"162.62.62.152"`
	// Places are the match servers in reach, the nearest first.
	Places []GamePlace `json:"places"`
	// NoUdp marks a tunnel that turns the UDP of its users away, so a match cannot run through it.
	NoUdp bool   `json:"noUdp" example:"false"`
	Error string `json:"error" example:""`
}

// GameTestState is the last game test, live while Running, with what a new one can use.
type GameTestState struct {
	Running    bool             `json:"running" example:"false"`
	StartedAt  int64            `json:"startedAt" example:"1763600000"`
	FinishedAt int64            `json:"finishedAt" example:"1763600300"`
	Target     string           `json:"target" example:"nearest"`
	Seconds    int              `json:"seconds" example:"300"`
	Columns    []GameTestColumn `json:"columns"`
	Paths      []SiteCheckPath  `json:"paths"`
	Targets    []sitecheck.Site `json:"targets"`
}

type gameRun struct {
	StartedAt  int64            `json:"startedAt"`
	FinishedAt int64            `json:"finishedAt"`
	Target     string           `json:"target"`
	Columns    []GameTestColumn `json:"columns"`
}

// gameTests is shared by every service value; trips holds the echoes of the running test, a list per column.
var gameTests struct {
	mu      sync.Mutex
	loaded  bool
	running bool
	last    gameRun
	trips   [][]gameping.Trip
	cancel  context.CancelFunc
}

func (s *SiteCheckService) gameTargets() []sitecheck.Site {
	return slices.DeleteFunc(siteList(s.custom()), func(site sitecheck.Site) bool { return !site.PingOnly })
}

func (s *SiteCheckService) loadGame() {
	if gameTests.loaded {
		return
	}
	gameTests.loaded = true
	if raw, err := s.settings.getString(gameTestLastKey); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &gameTests.last)
	}
}

// GameState returns the last game test with everything counted up to now.
func (s *SiteCheckService) GameState() (GameTestState, error) {
	paths, err := s.Paths()
	if err != nil {
		return GameTestState{}, err
	}
	targets := s.gameTargets()
	gameTests.mu.Lock()
	defer gameTests.mu.Unlock()
	s.loadGame()
	last := gameTests.last
	return GameTestState{
		Running: gameTests.running, StartedAt: last.StartedAt, FinishedAt: last.FinishedAt, Target: last.Target,
		Seconds: int(gametest.Length / time.Second), Columns: gameColumns(), Paths: paths, Targets: targets,
	}, nil
}

// gameColumns must be called with gameTests locked.
func gameColumns() []GameTestColumn {
	columns := make([]GameTestColumn, len(gameTests.last.Columns))
	for i, c := range gameTests.last.Columns {
		if gameTests.running {
			c.Summary = gametest.Summarize(gameTests.trips[i])
		}
		c.Places = append([]GamePlace{}, c.Places...)
		columns[i] = c
	}
	return columns
}

// StartGame pings match servers for five minutes over the given paths, or over all of them when none is named.
func (s *SiteCheckService) StartGame(keys []string, target string) error {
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
	if target == "" {
		target = GameTargetNearest
	}
	tunnels, err := s.tunnels.GetAll()
	if err != nil {
		return err
	}
	noUDP := map[string]bool{}
	for _, t := range tunnels {
		noUDP[SitePathTunnel+":"+strconv.Itoa(t.Id)] = !t.RelayUDP
	}
	targets := s.gameTargets()
	if target != GameTargetNearest && !slices.ContainsFunc(targets, func(site sitecheck.Site) bool { return site.Id == target }) {
		return fmt.Errorf("%q is not a match server of the list", target)
	}

	gameTests.mu.Lock()
	defer gameTests.mu.Unlock()
	s.loadGame()
	if gameTests.running {
		return ErrGameTestRunning
	}
	columns := make([]GameTestColumn, len(paths))
	for i, p := range paths {
		columns[i] = GameTestColumn{SiteCheckPath: p, Places: []GamePlace{}, NoUdp: noUDP[p.Key]}
	}
	ctx, cancel := context.WithTimeout(context.Background(), gameTestTimeout)
	gameTests.running, gameTests.cancel = true, cancel
	gameTests.trips = make([][]gameping.Trip, len(paths))
	gameTests.last = gameRun{StartedAt: time.Now().Unix(), Target: target, Columns: columns}
	go s.runGame(ctx, cancel, paths, targets, target)
	return nil
}

func (s *SiteCheckService) StopGame() {
	gameTests.mu.Lock()
	defer gameTests.mu.Unlock()
	if gameTests.cancel != nil {
		gameTests.cancel()
	}
}

func (s *SiteCheckService) runGame(ctx context.Context, cancel context.CancelFunc, paths []SiteCheckPath, targets []sitecheck.Site, target string) {
	defer cancel()
	var wg sync.WaitGroup
	for i, p := range paths {
		wg.Go(func() {
			if err := s.gameOver(ctx, i, p, targets, target); err != nil && ctx.Err() == nil {
				onGameColumn(i, func(c *GameTestColumn) { c.Error = err.Error() })
			}
		})
	}
	wg.Wait()

	// Stored before the test counts as over, so nobody can find it finished but not kept.
	gameTests.mu.Lock()
	defer gameTests.mu.Unlock()
	gameTests.last.Columns = gameColumns()
	gameTests.last.FinishedAt = time.Now().Unix()
	gameTests.running, gameTests.trips, gameTests.cancel = false, nil, nil
	raw, err := json.Marshal(gameTests.last)
	if err == nil {
		err = s.settings.saveSetting(gameTestLastKey, string(raw))
	}
	if err != nil {
		logger.Warning("game test: keep the result failed:", err)
	}
}

func onGameColumn(i int, change func(*GameTestColumn)) {
	gameTests.mu.Lock()
	defer gameTests.mu.Unlock()
	change(&gameTests.last.Columns[i])
}

// gameOver finds the match servers in reach of one path, picks the one to test and pings it to the end.
func (s *SiteCheckService) gameOver(ctx context.Context, i int, p SiteCheckPath, targets []sitecheck.Site, target string) error {
	ping, err := s.pingOver(p)
	if err != nil {
		return err
	}
	finders := len(targets)
	if p.Kind == SitePathNode {
		finders = gameNodeFinders
	}
	places, err := gamePlaces(ctx, ping, targets, finders)
	if err != nil {
		return err
	}
	if target == GameTargetNearest {
		target = places[0].Id
	}
	at := slices.IndexFunc(targets, func(site sitecheck.Site) bool { return site.Id == target })
	onGameColumn(i, func(c *GameTestColumn) { c.Places, c.Target = places, target })
	host, err := gametest.Follow(ctx, ping, targets[at].Pings(), gametest.Echoes, gametest.Gap, func(t gameping.Trip) {
		gameTests.mu.Lock()
		defer gameTests.mu.Unlock()
		gameTests.trips[i] = append(gameTests.trips[i], t)
	})
	onGameColumn(i, func(c *GameTestColumn) { c.Host = host })
	return err
}

// gamePlaces asks every country for a few echoes, the nearest first. It fails when none of them answers.
func gamePlaces(ctx context.Context, ping sitecheck.PingFunc, targets []sitecheck.Site, finders int) ([]GamePlace, error) {
	places := make([]GamePlace, len(targets))
	errs := make([]error, len(targets))
	slots := make(chan struct{}, finders)
	var wg sync.WaitGroup
	for i, site := range targets {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			var trips []gameping.Trip
			_, errs[i] = ping(ctx, site.Pings(), gameFindEchoes, gametest.Gap, func(t gameping.Trip) { trips = append(trips, t) })
			places[i] = GamePlace{Id: site.Id, Name: site.Name, PingMs: gametest.Summarize(trips).PingMs}
		})
	}
	wg.Wait()
	places = slices.DeleteFunc(places, func(p GamePlace) bool { return p.PingMs == 0 })
	if len(places) == 0 {
		// A path that is down says why; silence of one country says nothing about the others.
		for _, err := range errs {
			if err != nil && !errors.Is(err, gameping.ErrNoAnswer) {
				return nil, err
			}
		}
		return nil, gameping.ErrNoAnswer
	}
	slices.SortStableFunc(places, func(a, b GamePlace) int {
		switch {
		case a.PingMs < b.PingMs:
			return -1
		case a.PingMs > b.PingMs:
			return 1
		}
		return 0
	})
	return places, nil
}

func (s *SiteCheckService) pingOver(p SiteCheckPath) (sitecheck.PingFunc, error) {
	_, ref, _ := strings.Cut(p.Key, ":")
	switch p.Kind {
	case SitePathNode:
		id, err := strconv.Atoi(ref)
		if err != nil {
			return nil, err
		}
		remote, err := s.tunnels.remoteFor(id)
		if err != nil {
			return nil, err
		}
		return pingFromNode(remote.PingGame), nil
	case SitePathTunnel:
		id, err := strconv.Atoi(ref)
		if err != nil {
			return nil, err
		}
		dial, linkAddr, err := s.tunnels.SpeedtestLink(id)
		if err != nil {
			return nil, err
		}
		return sitecheck.Through(dial, linkAddr).Ping, nil
	case SitePathReverse:
		dial, linkAddr, err := s.tunnels.SpeedtestReverse(ref)
		if err != nil {
			return nil, err
		}
		return sitecheck.Through(dial, linkAddr).Ping, nil
	}
	return sitecheck.PingHere, nil
}

// pingFromNode asks a node for one short stretch after another, so no call to it lasts long.
func pingFromNode(call func(context.Context, runtime.GamePingRequest) (runtime.GamePingAnswer, error)) sitecheck.PingFunc {
	return func(ctx context.Context, addrs []netip.Addr, count int, gap time.Duration, each func(gameping.Trip)) (string, error) {
		target := ""
		for left := count; left > 0; {
			request := runtime.GamePingRequest{Addrs: addrs, Count: min(left, gameNodeChunk), GapMs: int(gap / time.Millisecond)}
			answer, err := call(ctx, request)
			if err != nil {
				return target, err
			}
			if answer.Target == "" {
				return target, gameping.ErrNoAnswer
			}
			for _, t := range answer.Trips {
				each(t)
			}
			if target == "" {
				ip, err := netip.ParseAddr(answer.Target)
				if err != nil {
					return "", fmt.Errorf("the node named no address it pinged: %w", err)
				}
				target, addrs = answer.Target, []netip.Addr{ip}
			}
			left -= request.Count
		}
		return target, nil
	}
}

// PingGameHere pings match servers from this server; a managing panel asks for it.
func (s *SiteCheckService) PingGameHere(ctx context.Context, request runtime.GamePingRequest) (runtime.GamePingAnswer, error) {
	gap := time.Duration(request.GapMs) * time.Millisecond
	if len(request.Addrs) == 0 || len(request.Addrs) > gameMaxAddrs || request.Count < 1 || request.Count > gameNodeChunk ||
		gap < gametest.Gap || gap > time.Second {
		return runtime.GamePingAnswer{}, errors.New("the ping request is out of range")
	}
	for _, a := range request.Addrs {
		if !speedtest.Pingable(a) {
			return runtime.GamePingAnswer{}, fmt.Errorf("%s is not a public address", a)
		}
	}
	answer := runtime.GamePingAnswer{Trips: []gameping.Trip{}}
	target, err := gameping.Ping(ctx, request.Addrs, request.Count, gap, func(t gameping.Trip) { answer.Trips = append(answer.Trips, t) })
	if errors.Is(err, gameping.ErrNoAnswer) {
		return answer, nil
	}
	if err != nil {
		return runtime.GamePingAnswer{}, err
	}
	answer.Target = target.String()
	return answer, nil
}
