package main

import (
	"io"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	users       = 8
	upWindow    = 64 // chunks on the way at once in one upload
	burst       = 100
	failoverAt  = 6 * time.Second
	failoverFor = 24 * time.Second
)

// Result is one engine in one round. Speeds are Mbit/s and times are ms; -1 means not measured.
type Result struct {
	Engine      string  `json:"engine"`
	Round       int     `json:"round"`
	At          string  `json:"at"`
	Connected   bool    `json:"connected"`
	ReadySec    float64 `json:"readySec"`
	Ping        float64 `json:"ping"`
	PingLoad    float64 `json:"pingUnderLoad"`
	DownOne     float64 `json:"downOne"`
	Down        float64 `json:"down"`
	DownEach    []int   `json:"downEachSecond,omitempty"`
	Up          float64 `json:"up"`
	NewOK       int     `json:"newConnectionsOK"`
	UsersKept   int     `json:"usersKept"`
	LongestStop float64 `json:"longestStopSec"`
	CPUSec      float64 `json:"cpuSec"`
	MemoryMB    int64   `json:"memoryMB"`
	Way         string  `json:"way,omitempty"`
	LimitKB     int64   `json:"limitKB,omitempty"`
	Log         string  `json:"log,omitempty"`
}

func newResult(engine string, round int) Result {
	return Result{
		Engine: engine, Round: round, At: time.Now().UTC().Format(time.RFC3339),
		Ping: -1, PingLoad: -1, DownOne: -1, Down: -1, Up: -1, NewOK: -1, UsersKept: -1, LongestStop: -1,
	}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func median(v []time.Duration) float64 {
	if len(v) == 0 {
		return -1
	}
	slices.Sort(v)
	return round1(float64(v[len(v)/2].Microseconds()) / 1000)
}

// connect waits until the tunnel carries a connection.
func (l caller) connect(until time.Time) bool {
	for time.Now().Before(until) {
		if l.fresh() == nil {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

func (l caller) pings(stop <-chan struct{}, most int) (all []time.Duration) {
	c, err := l.open(opEcho, time.Minute)
	if err != nil {
		return nil
	}
	defer c.Close()
	for range most {
		select {
		case <-stop:
			return all
		case <-time.After(50 * time.Millisecond):
		}
		d, err := echo(c, openWait)
		if err != nil {
			return all
		}
		all = append(all, d)
	}
	return all
}

// speed moves data over n connections for d or until maxMB, and returns the mean after a warm-up of a
// quarter of the time, with the speed of each second.
func (l caller) speed(op byte, n int, d time.Duration, maxMB int) (float64, []int) {
	var moved atomic.Int64
	start := time.Now()
	end := start.Add(d)
	var wg sync.WaitGroup
	for range n {
		wg.Go(func() { l.move(op, end, &moved, int64(maxMB)<<20) })
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	type mark struct {
		at    time.Duration
		bytes int64
	}
	marks := []mark{{}}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for going := true; going; {
		select {
		case <-tick.C:
		case <-done:
			going = false
		}
		marks = append(marks, mark{time.Since(start), moved.Load()})
	}
	rate := func(a, b mark) float64 { return float64(b.bytes-a.bytes) * 8 / 1e6 / (b.at - a.at).Seconds() }
	var each []int
	for i := 1; i < len(marks); i++ {
		if marks[i].at-marks[i-1].at > 500*time.Millisecond {
			each = append(each, int(rate(marks[i-1], marks[i])))
		}
	}
	return round1(rate(marks[(len(marks)-1)/4], marks[len(marks)-1])), each
}

func (l caller) move(op byte, end time.Time, moved *atomic.Int64, most int64) {
	c, err := l.open(op, time.Until(end))
	if err != nil {
		return
	}
	defer c.Close()
	_ = c.SetDeadline(end)
	buf := make([]byte, chunk)
	if op == opDownload {
		for moved.Load() < most {
			n, err := c.Read(buf)
			moved.Add(int64(n))
			if err != nil {
				return
			}
		}
		return
	}
	room := make(chan struct{}, upWindow)
	go func() {
		one := make([]byte, 1)
		for {
			if _, err := io.ReadFull(c, one); err != nil {
				return
			}
			moved.Add(chunk)
			<-room
		}
	}()
	for moved.Load() < most {
		select {
		case room <- struct{}{}:
		case <-time.After(time.Until(end)):
			return
		}
		if _, err := c.Write(buf); err != nil {
			return
		}
	}
}

func (l caller) measure(r *Result, maxMB int) {
	r.Ping = median(l.pings(nil, 20))
	r.DownOne, _ = l.speed(opDownload, 1, 5*time.Second, maxMB)
	stop, load := make(chan struct{}), make(chan []time.Duration, 1)
	go func() {
		time.Sleep(time.Second)
		load <- l.pings(stop, 1000)
	}()
	r.Down, r.DownEach = l.speed(opDownload, users, 12*time.Second, maxMB)
	close(stop)
	r.PingLoad = median(<-load)
	r.Up, _ = l.speed(opUpload, users, 8*time.Second, maxMB)
	var ok atomic.Int64
	var wg sync.WaitGroup
	for range burst {
		wg.Go(func() {
			if l.fresh() == nil {
				ok.Add(1)
			}
		})
	}
	wg.Wait()
	r.NewOK = int(ok.Load())
}

// failover keeps users connected while the HTTPS port goes dead, and notes who stayed and the longest silence.
func (l caller) failover(r *Result, block func()) {
	end := time.Now().Add(failoverFor)
	time.AfterFunc(failoverAt, block)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var kept int
	var worst time.Duration
	for range users {
		wg.Go(func() {
			c, err := l.open(opEcho, time.Minute)
			if err != nil {
				return
			}
			defer c.Close()
			var longest time.Duration
			for time.Now().Before(end) {
				d, err := echo(c, failoverFor)
				if err != nil {
					return
				}
				longest = max(longest, d)
				time.Sleep(100 * time.Millisecond)
			}
			mu.Lock()
			defer mu.Unlock()
			kept++
			worst = max(worst, longest)
		})
	}
	wg.Wait()
	r.UsersKept = kept
	if kept > 0 {
		r.LongestStop = round1(worst.Seconds())
	}
	r.Down, r.DownEach = l.speed(opDownload, users, 5*time.Second, 1<<20)
}
