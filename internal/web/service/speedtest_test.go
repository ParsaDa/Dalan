package service

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
)

func newSpeedtestService(t *testing.T, run func(context.Context, SpeedtestTarget, func(speedtest.Update)) (speedtest.SpeedtestResult, error)) *SpeedtestService {
	t.Helper()
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	return &SpeedtestService{run: run}
}

func waitIdle(t *testing.T, s *SpeedtestService, id ...SpeedtestTarget) SpeedtestStatus {
	target := ServerSpeedtest
	if len(id) > 0 {
		target = id[0]
	}
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if st := s.Status(target); !st.Running {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the speed test never finished")
	return SpeedtestStatus{}
}

func resultWith(down float64) speedtest.SpeedtestResult {
	return speedtest.SpeedtestResult{Server: speedtest.SpeedtestServer{ID: "1", Sponsor: "ISP"}, PingMs: 12, DownMbps: down, UpMbps: 5, At: 1}
}

func TestStartRefusesASecondRunWhileOneIsRunning(t *testing.T) {
	release := make(chan struct{})
	s := newSpeedtestService(t, func(ctx context.Context, _ SpeedtestTarget, _ func(speedtest.Update)) (speedtest.SpeedtestResult, error) {
		<-release
		return resultWith(100), nil
	})

	if err := s.Start(ServerSpeedtest); err != nil {
		t.Fatal(err)
	}
	if err := s.Start(ServerSpeedtest); !errors.Is(err, ErrSpeedtestRunning) {
		t.Fatalf("second Start err = %v, want ErrSpeedtestRunning", err)
	}
	close(release)
	waitIdle(t, s)
	if err := s.Start(ServerSpeedtest); err != nil {
		t.Fatalf("Start after the first run finished: %v", err)
	}
	waitIdle(t, s)
}

func TestStatusFollowsTheRunAndKeepsTheFinishedResult(t *testing.T) {
	step := make(chan struct{})
	s := newSpeedtestService(t, func(ctx context.Context, _ SpeedtestTarget, emit func(speedtest.Update)) (speedtest.SpeedtestResult, error) {
		emit(speedtest.Update{Phase: speedtest.PhaseDownload, Progress: 0.5, Mbps: 77})
		<-step
		return resultWith(90), nil
	})
	if err := s.Start(ServerSpeedtest); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	var live SpeedtestStatus
	for time.Now().Before(deadline) {
		if live = s.Status(ServerSpeedtest); live.Mbps == 77 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !live.Running || live.Phase != speedtest.PhaseDownload || live.Progress != 0.5 || live.Mbps != 77 {
		t.Fatalf("live status = %+v", live)
	}
	close(step)

	done := waitIdle(t, s)
	if done.Result == nil || done.Result.DownMbps != 90 || done.Error != "" {
		t.Fatalf("finished status = %+v, want the result and no error", done)
	}
}

func TestStatusKeepsTheChosenServerAndTheFinishedDownloadWhileTheUploadRuns(t *testing.T) {
	step := make(chan struct{})
	s := newSpeedtestService(t, func(ctx context.Context, _ SpeedtestTarget, emit func(speedtest.Update)) (speedtest.SpeedtestResult, error) {
		emit(speedtest.Update{Phase: speedtest.PhasePing, Server: speedtest.SpeedtestServer{ID: "7", Name: "Frankfurt"}})
		emit(speedtest.Update{Phase: speedtest.PhaseUpload, DownMbps: 240})
		emit(speedtest.Update{Phase: speedtest.PhaseUpload, Progress: 0.2, Mbps: 31})
		<-step
		return resultWith(90), nil
	})
	if err := s.Start(ServerSpeedtest); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	var live SpeedtestStatus
	for time.Now().Before(deadline) {
		if live = s.Status(ServerSpeedtest); live.Mbps == 31 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if live.Server.ID != "7" || live.Server.Name != "Frankfurt" || live.DownMbps != 240 || live.Mbps != 31 {
		t.Fatalf("live status = %+v, want the server, the download so far and the upload rate", live)
	}
	close(step)
	if done := waitIdle(t, s); done.Server.ID != "" || done.DownMbps != 0 {
		t.Fatalf("a finished run keeps only its result, got %+v", done)
	}
}

func TestAFailedRunReportsItsErrorAndLeavesTheHistoryAlone(t *testing.T) {
	s := newSpeedtestService(t, func(ctx context.Context, _ SpeedtestTarget, _ func(speedtest.Update)) (speedtest.SpeedtestResult, error) {
		return speedtest.SpeedtestResult{}, errors.New("could not get the server list from speedtest.net: status 503")
	})
	if err := s.Start(ServerSpeedtest); err != nil {
		t.Fatal(err)
	}
	st := waitIdle(t, s)
	if st.Error != "could not get the server list from speedtest.net: status 503" || st.Result != nil {
		t.Fatalf("status = %+v, want the error and no result", st)
	}
	if h, err := s.History(ServerSpeedtest); err != nil || len(h) != 0 {
		t.Fatalf("history = %v, %v; want empty", h, err)
	}
}

func TestHistoryKeepsTheNewestTwentyAndSurvivesANewService(t *testing.T) {
	n := 0
	s := newSpeedtestService(t, func(ctx context.Context, _ SpeedtestTarget, _ func(speedtest.Update)) (speedtest.SpeedtestResult, error) {
		n++
		return resultWith(float64(n)), nil
	})
	for range speedtestHistoryLimit + 3 {
		if err := s.Start(ServerSpeedtest); err != nil {
			t.Fatal(err)
		}
		waitIdle(t, s)
	}

	h, err := (&SpeedtestService{}).History(ServerSpeedtest)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != speedtestHistoryLimit {
		t.Fatalf("history length = %d, want %d", len(h), speedtestHistoryLimit)
	}
	if h[0].DownMbps != float64(speedtestHistoryLimit+3) || h[len(h)-1].DownMbps != 4 {
		t.Fatalf("history runs %v..%v, want newest first from %d down to 4", h[0].DownMbps, h[len(h)-1].DownMbps, speedtestHistoryLimit+3)
	}
}

func TestTunnelRunsWaitTheirTurnAndKeepTheirOwnHistory(t *testing.T) {
	step := make(chan struct{})
	s := newSpeedtestService(t, func(ctx context.Context, id SpeedtestTarget, _ func(speedtest.Update)) (speedtest.SpeedtestResult, error) {
		<-step
		return resultWith(float64(len(id))), nil
	})
	reverse := ReverseSpeedtest("r-de")
	for _, target := range []SpeedtestTarget{TunnelSpeedtest(7), reverse} {
		if err := s.Start(target); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Start(reverse); !errors.Is(err, ErrSpeedtestRunning) {
		t.Fatalf("a target that already waits: err = %v, want ErrSpeedtestRunning", err)
	}
	if first, second := s.Status("7"), s.Status(reverse); !first.Running || first.Queued || second.Running || !second.Queued {
		t.Fatalf("first = %+v, second = %+v; want one running and one in line", first, second)
	}
	over, err := s.Overview()
	if err != nil || len(over) != 2 || !over[0].Running || !over[1].Queued || over[1].Target != "reverse:r-de" {
		t.Fatalf("overview = %+v, %v", over, err)
	}
	step <- struct{}{}
	waitIdle(t, s, "7")
	step <- struct{}{}
	deadline := time.Now().Add(3 * time.Second)
	for s.Status(reverse).Result == nil && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}

	for target, want := range map[SpeedtestTarget]int{"7": 1, reverse: 1, "8": 0, ServerSpeedtest: 0} {
		if h, err := s.History(target); err != nil || len(h) != want {
			t.Errorf("history of %s = %v, %v; want %d", target, h, err, want)
		}
	}
	if over, err = s.Overview(); err != nil || over[1].Last == nil || over[1].Last.DownMbps != float64(len(reverse)) || over[1].Queued {
		t.Fatalf("overview after both = %+v, %v", over, err)
	}
}

func TestStopEndsTheRunningTestAndTakesAWaitingOneOutOfTheLine(t *testing.T) {
	ran := make(chan SpeedtestTarget, 3)
	s := newSpeedtestService(t, func(ctx context.Context, id SpeedtestTarget, _ func(speedtest.Update)) (speedtest.SpeedtestResult, error) {
		ran <- id
		if id == "3" {
			return resultWith(3), nil
		}
		<-ctx.Done()
		return speedtest.SpeedtestResult{PingMs: 9, DownMbps: 40}, ctx.Err()
	})
	for _, target := range []SpeedtestTarget{"1", "2", "3"} {
		if err := s.Start(target); err != nil {
			t.Fatal(err)
		}
	}
	<-ran
	s.Stop("2")
	s.Stop("1")

	if next := <-ran; next != "3" {
		t.Fatalf("after the stop tunnel %s ran, want 3: 2 was taken out of the line", next)
	}
	st := waitIdle(t, s, "1")
	if st.ErrorCode != speedtest.CodeStopped || st.Result == nil || st.Result.DownMbps != 40 {
		t.Fatalf("status of the stopped run = %+v, want what it had measured", st)
	}
	if h, _ := s.History("1"); len(h) != 0 {
		t.Fatalf("history = %v, a stopped run is no result to compare with", h)
	}
	waitIdle(t, s, "3")
}

func TestADeletedTunnelLeavesNoHistoryForTheNextOneWithItsId(t *testing.T) {
	s := newSpeedtestService(t, func(context.Context, SpeedtestTarget, func(speedtest.Update)) (speedtest.SpeedtestResult, error) {
		return resultWith(1), nil
	})
	for _, target := range []SpeedtestTarget{"1", "2"} {
		if err := s.Start(target); err != nil {
			t.Fatal(err)
		}
		waitIdle(t, s, target)
	}
	s.Forget("1")
	if h, _ := s.History("1"); len(h) != 0 || s.Status("1").Result != nil {
		t.Fatalf("history = %v, status = %+v; want both gone", h, s.Status("1"))
	}
	if h, _ := s.History("2"); len(h) != 1 {
		t.Fatalf("the other tunnel lost its history: %v", h)
	}
}
