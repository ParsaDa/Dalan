package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
)

func reportProbeFiles(one, two string) error {
	a, err := os.Open(one)
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := os.Open(two)
	if err != nil {
		return err
	}
	defer b.Close()
	return reportProbes(os.Stdout, a, b)
}

type probeKey struct {
	kind, opener, to string
	round            int
}

// reportProbes joins what both sides saw into one line per kind, direction and round.
func reportProbes(out io.Writer, files ...io.Reader) error {
	seen := map[probeKey]map[int]Probe{}
	at := map[probeKey]string{}
	for _, f := range files {
		lines := bufio.NewScanner(f)
		for lines.Scan() {
			var r Probe
			if err := json.Unmarshal(lines.Bytes(), &r); err != nil {
				return err
			}
			k := probeKey{r.Kind, r.Opener, r.To, r.Round}
			if seen[k] == nil {
				seen[k], at[k] = map[int]Probe{}, r.At
			}
			if old, ok := seen[k][r.Try]; !ok || r.Counted && !old.Counted {
				seen[k][r.Try] = r
			}
		}
		if err := lines.Err(); err != nil {
			return err
		}
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "round\tUTC\tkind\topened from\tdata to\t"+strings.Repeat("try\t", probeTries))
	for _, k := range sortedProbes(seen) {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t", k.round, at[k][11:16], k.kind, k.opener, k.to)
		for try := range probeTries {
			r, ok := seen[k][try+1]
			if !ok {
				r.End = "-"
			}
			fmt.Fprintf(w, "%s\t", r.say())
		}
		fmt.Fprintln(w)
	}
	return w.Flush()
}

func sortedProbes(seen map[probeKey]map[int]Probe) []probeKey {
	var keys []probeKey
	for k := range seen {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b probeKey) int {
		if a.round != b.round {
			return a.round - b.round
		}
		if a.kind != b.kind {
			return slices.Index(probeKinds, a.kind) - slices.Index(probeKinds, b.kind)
		}
		return strings.Compare(b.opener+b.to, a.opener+a.to)
	})
	return keys
}

func (r Probe) say() string {
	packets := r.Kind == kindUDP || r.Kind == kindPing
	amount := fmt.Sprintf("%.2f MB", float64(r.Arrived)/(1<<20))
	if packets {
		amount = fmt.Sprintf("packet %d", r.Last)
	}
	switch {
	case r.Counted && r.End == endAll && packets:
		return fmt.Sprintf("ok, %.1f%% lost", 100*float64(r.Sent-r.Arrived)/float64(r.Sent))
	case r.SlowedAt > 0:
		return fmt.Sprintf("SLOWED after %.1f MB", float64(r.SlowedAt)/(1<<20))
	case r.Counted && r.End == endAll:
		return "ok"
	case r.End == endQuiet, r.End == endClosed:
		return strings.ToUpper(r.End) + " after " + amount
	case r.End == endTime:
		return "slow, " + amount
	case r.End == endSent:
		return "NOTHING ARRIVED"
	}
	return strings.ToUpper(r.End)
}
