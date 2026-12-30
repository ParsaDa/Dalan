// Package gametest turns the echoes of a long ping into what a player notices: lag, lost packets and cuts.
package gametest

import (
	"math"
	"slices"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
)

const (
	// Gap is the pace of the echoes and Length how long a test lasts.
	Gap    = 100 * time.Millisecond
	Length = 5 * time.Minute
	Echoes = int(Length / Gap)
	// PointEvery is the time one point of the chart covers.
	PointEvery = 5 * time.Second

	VerdictGood     = "good"
	VerdictPlayable = "playable"
	VerdictBad      = "bad"

	// An echo this much over the usual ping is felt as a jump.
	spikeMs = 50
	// A shorter test says too little for a verdict.
	minEchoes = int(10 * time.Second / Gap)
)

// Point is one stretch of the test.
type Point struct {
	// PingMs is the median of the stretch, 0 when nothing came back, and WorstMs the slowest echo.
	PingMs  float64 `json:"pingMs" example:"54.2"`
	WorstMs float64 `json:"worstMs" example:"71.8"`
	// LossPercent is how much of the stretch was lost.
	LossPercent float64 `json:"lossPercent" example:"2"`
}

// Summary is a whole test, or the part of it done so far.
type Summary struct {
	Echoes int `json:"echoes" example:"3000"`
	// PingMs is the median, and WayMs the part of it between this server and the exit server of a tunnel.
	PingMs      float64 `json:"pingMs" example:"54.2"`
	WayMs       float64 `json:"wayMs" example:"47.9"`
	JitterMs    float64 `json:"jitterMs" example:"3.1"`
	LossPercent float64 `json:"lossPercent" example:"0.2"`
	// Spikes counts the jumps in ping, a run of slow echoes being one.
	Spikes int `json:"spikes" example:"4"`
	// LongestCutMs is the longest stretch in which every echo was lost.
	LongestCutMs int `json:"longestCutMs" example:"300"`
	// Verdict is good, playable or bad, and empty until there is enough to tell.
	Verdict string  `json:"verdict" example:"good"`
	Points  []Point `json:"points"`
}

func Summarize(trips []gameping.Trip) Summary {
	s := Summary{Echoes: len(trips), Points: []Point{}}
	if len(trips) == 0 {
		return s
	}
	s.PingMs, s.LossPercent = medianAndLoss(trips)
	var ways []float64
	var steps, last float64
	cut, spiking, answered := 0, false, 0
	for _, t := range trips {
		if t.Lost {
			cut++
			s.LongestCutMs = max(s.LongestCutMs, cut*int(Gap/time.Millisecond))
			continue
		}
		cut = 0
		if answered > 0 {
			steps += math.Abs(t.Ms - last)
		}
		answered, last = answered+1, t.Ms
		ways = append(ways, t.WayMs)
		slow := t.Ms > s.PingMs+spikeMs
		if slow && !spiking {
			s.Spikes++
		}
		spiking = slow
	}
	s.WayMs = median(ways)
	if answered > 1 {
		s.JitterMs = tenth(steps / float64(answered-1))
	}
	for part := range slices.Chunk(trips, int(PointEvery/Gap)) {
		p := Point{}
		p.PingMs, p.LossPercent = medianAndLoss(part)
		for _, t := range part {
			p.WorstMs = max(p.WorstMs, tenth(t.Ms))
		}
		s.Points = append(s.Points, p)
	}
	s.Verdict = s.verdict()
	return s
}

// verdict follows what a shooter needs: a steady ping matters more than a low one.
func (s Summary) verdict() string {
	switch {
	case s.Echoes < minEchoes:
		return ""
	case s.LossPercent < 1 && s.JitterMs < 10 && s.PingMs > 0 && s.PingMs < 100 && s.LongestCutMs < 1000:
		return VerdictGood
	case s.LossPercent < 3 && s.JitterMs < 25 && s.PingMs > 0 && s.PingMs < 180 && s.LongestCutMs < 3000:
		return VerdictPlayable
	}
	return VerdictBad
}

func medianAndLoss(trips []gameping.Trip) (ping, loss float64) {
	var ms []float64
	for _, t := range trips {
		if !t.Lost {
			ms = append(ms, t.Ms)
		}
	}
	return median(ms), tenth(100 * float64(len(trips)-len(ms)) / float64(len(trips)))
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	slices.Sort(values)
	return tenth(values[len(values)/2])
}

func tenth(v float64) float64 { return math.Round(v*10) / 10 }
