package gametest

import (
	"reflect"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
)

// steady is n echoes that swing by one millisecond around ms, most of it on the way to the exit server.
func steady(n int, ms float64) []gameping.Trip {
	trips := make([]gameping.Trip, n)
	for i := range trips {
		trips[i] = gameping.Trip{Ms: ms + float64(i%2), WayMs: ms - 10}
	}
	return trips
}

func lose(trips []gameping.Trip, at, n int) {
	for i := range n {
		trips[at+i] = gameping.Trip{Lost: true}
	}
}

func TestSummarizeCountsWhatAPlayerNotices(t *testing.T) {
	trips := steady(200, 50)
	lose(trips, 20, 3)
	lose(trips, 60, 1)
	for _, i := range []int{100, 101, 102, 150} {
		trips[i].Ms = 180
	}
	got := Summarize(trips)
	if got.Echoes != 200 || got.PingMs != 51 || got.WayMs != 40 || got.LossPercent != 2 || got.Spikes != 2 || got.LongestCutMs != 300 {
		t.Errorf("summary = %+v", got)
	}
	want := []Point{{51, 51, 6}, {51, 51, 2}, {51, 180, 0}, {51, 180, 0}}
	if !reflect.DeepEqual(got.Points, want) {
		t.Errorf("points = %+v\nwant     %+v", got.Points, want)
	}
}

func TestVerdict(t *testing.T) {
	const enough = 1000
	broken := func(at, n int) []gameping.Trip {
		trips := steady(enough, 50)
		lose(trips, at, n)
		return trips
	}
	swinging := func(by float64) []gameping.Trip {
		trips := steady(enough, 50)
		for i := range trips {
			trips[i].Ms += float64(i%2) * by
		}
		return trips
	}
	scattered := steady(enough, 50)
	for i := 0; i < enough; i += 50 {
		lose(scattered, i, 1)
	}
	silent := make([]gameping.Trip, enough)
	lose(silent, 0, enough)
	for name, tc := range map[string]struct {
		trips []gameping.Trip
		want  string
	}{
		"steady and near":       {steady(enough, 50), VerdictGood},
		"steady but far":        {steady(enough, 140), VerdictPlayable},
		"too far":               {steady(enough, 200), VerdictBad},
		"2 % lost":              {scattered, VerdictPlayable},
		"one cut of 2 s":        {broken(500, 20), VerdictPlayable},
		"one cut of 4 s":        {broken(500, 40), VerdictBad},
		"ping swings by 15 ms":  {swinging(15), VerdictPlayable},
		"ping swings by 60 ms":  {swinging(60), VerdictBad},
		"nothing came back":     {silent, VerdictBad},
		"only just got started": {steady(minEchoes-1, 50), ""},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Summarize(tc.trips); got.Verdict != tc.want {
				t.Errorf("verdict %q, want %q (%.1f ms, jitter %.1f, lost %.1f %%, cut %d ms)", got.Verdict, tc.want, got.PingMs, got.JitterMs, got.LossPercent, got.LongestCutMs)
			}
		})
	}
}
