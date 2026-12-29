package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestFellAtTellsAThrottleFromASlowLine(t *testing.T) {
	const w = streamPace / 2 // what one window carries at full pace
	for _, c := range []struct {
		name  string
		parts []int64
		want  int64
	}{
		{"steady", []int64{w, w, w, w, w, w}, 0},
		{"throttled after two windows", []int64{w, w, w / 50, w / 50, w / 50, w / 50}, 2 * w},
		{"a pause that ends", []int64{w, 0, 0, 0, w, w, w}, 0},
		{"slow from the start", []int64{w / 10, w / 10, w / 10, w / 10, w / 10}, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			marks := []int64{0}
			for _, p := range c.parts {
				marks = append(marks, marks[len(marks)-1]+p)
			}
			if got := fellAt(append(marks, marks[len(marks)-1])); got != c.want {
				t.Fatalf("fell at %d, want %d", got, c.want)
			}
		})
	}
}

// cutter passes TCP on but drops what goes back to the opener after so many bytes, without closing anything.
func cutter(t *testing.T, to string, after int64) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.2:27560")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", to)
			if err != nil {
				in.Close()
				continue
			}
			go func() { _, _ = io.Copy(out, in); out.Close() }()
			go func() {
				_, _ = io.CopyN(in, out, after)
				_, _ = io.Copy(io.Discard, out)
			}()
		}
	}()
	return "127.0.0.2"
}

func TestProbeSaysWhereAConnectionWasCut(t *testing.T) {
	p := testPlan(t)
	p.Port = 27560
	at := probeTurn{kind: kindRandom, opener: sideIran, round: 1, at: time.Now()}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	files := make(chan []byte, 2)
	play := func(p Plan, side string) {
		found, err := playProbe(ctx, p, side, at)
		if err != nil {
			t.Error(err)
		}
		var b bytes.Buffer
		for _, r := range found {
			_ = json.NewEncoder(&b).Encode(r)
		}
		files <- b.Bytes()
	}
	near := p
	near.Abroad = cutter(t, "127.0.0.1:27561", 1<<20)
	p.Port = 27561
	go play(p, sideAbroad)
	play(near, sideIran)
	stop()
	var out strings.Builder
	if err := reportProbes(&out, bytes.NewReader(<-files), bytes.NewReader(<-files)); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"WENT SILENT after 1.00 MB", "iran         abroad   ok"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("the report lacks %q:\n%s", want, out.String())
		}
	}
}
