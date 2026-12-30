// Command enginetest compares tunnel engines between two real servers without a panel. It installs nothing: it
// lives in one folder, opens its ports only while it runs and leaves the servers' settings alone.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
)

const usage = `enginetest init   -iran IP -abroad IP -domain NAME [-port 8443] [-udp 20480-21503] [-dir kit]
enginetest check  -side iran|abroad
enginetest run    -side iran|abroad -start 2026-12-29T19:30:00Z [-rounds 3]
enginetest probe  -side iran|abroad -start 2026-12-29T19:30:00Z [-rounds 6] [-every 4h] [-kinds tls,udp]
enginetest report results-iran.jsonl
enginetest report probe-iran.jsonl probe-abroad.jsonl`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := do(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "enginetest:", err)
		stop()
		os.Exit(1) //nolint:gocritic // stop was called above
	}
}

func do(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage:\n" + usage)
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	self, err := os.Executable()
	if err != nil {
		return err
	}
	dir := fs.String("dir", filepath.Dir(self), "folder of the kit")
	side := fs.String("side", "", "iran or abroad")
	switch args[0] {
	case "dalan":
		if len(args) != 2 {
			return errors.New("dalan needs a file")
		}
		c, err := dalan.Load(args[1])
		if err != nil {
			return err
		}
		return dalan.Run(ctx, c)
	case "report":
		if len(args) == 3 {
			return reportProbeFiles(args[1], args[2])
		}
		if len(args) != 2 {
			return errors.New("report needs a results file, or the probe files of both sides")
		}
		f, err := os.Open(args[1])
		if err != nil {
			return err
		}
		defer f.Close()
		return report(f, os.Stdout)
	case "init":
		var p Plan
		fs.StringVar(&p.Iran, "iran", "", "IPv4 of the Iran server")
		fs.StringVar(&p.Abroad, "abroad", "", "IPv4 of the server abroad")
		fs.StringVar(&p.Domain, "domain", "", "domain of the Iran server")
		fs.StringVar(&p.Cert, "cert", "", "the domain's certificate, a path on the Iran server")
		fs.StringVar(&p.Key, "key", "", "the key of that certificate, a path on the Iran server")
		fs.StringVar(&p.UDPPorts, "udp", "20480-21503", "UDP range on the Iran server")
		fs.IntVar(&p.Port, "port", 8443, "HTTPS port on the Iran server")
		fs.IntVar(&p.MaxMB, "max-mb", 600, "most MB one speed test moves")
		engines := fs.String("engines", strings.Join(allEngines, ","), "what to test, in order")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		p.Engines = strings.Split(*engines, ",")
		if p.dir, err = filepath.Abs(*dir); err != nil {
			return err
		}
		return initKit(ctx, p)
	case "check", "run", "probe":
	default:
		return errors.New("usage:\n" + usage)
	}
	start := fs.String("start", "", "UTC time of the first engine, the same on both servers")
	rounds := fs.Int("rounds", 3, "how often every engine or kind of connection is tested")
	every := fs.Duration("every", 4*time.Hour, "probe: time from one round to the next")
	kinds := fs.String("kinds", strings.Join(usualKinds, ","), "probe: kinds of connection, of "+strings.Join(probeKinds, ", "))
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if !slices.Contains([]string{sideIran, sideAbroad}, *side) {
		return errors.New("-side must be iran or abroad")
	}
	if *dir, err = filepath.Abs(*dir); err != nil {
		return err
	}
	p, err := loadPlan(*dir)
	if err != nil {
		return err
	}
	if !check(ctx, p, *side, os.Stdout) {
		return errors.New("something the test needs is taken, nothing was started")
	}
	if args[0] == "check" {
		return nil
	}
	at, err := time.Parse(time.RFC3339, *start)
	if err != nil {
		return fmt.Errorf("-start: %w", err)
	}
	if time.Until(at) < 0 {
		return errors.New("-start has passed, give both servers a later time")
	}
	turns, probes := timetable(p.Engines, *rounds, at), probeTimetable(strings.Split(*kinds, ","), *rounds, *every, at)
	name := p.path("results-" + *side + ".jsonl")
	if args[0] == "probe" {
		for _, k := range strings.Split(*kinds, ",") {
			if !slices.Contains(probeKinds, k) {
				return fmt.Errorf("no kind %q, there are %s", k, strings.Join(probeKinds, ", "))
			}
		}
		if len(probes) == 0 || *every < time.Duration(len(probes) / *rounds)*probeSlot {
			return errors.New("-every is shorter than one round")
		}
		name = p.path("probe-" + *side + ".jsonl")
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if args[0] == "probe" {
		fmt.Printf("%d tests, over at %s\n", len(probes), probes[len(probes)-1].at.Add(probeSlot).UTC().Format(time.RFC3339))
		return runProbes(ctx, p, *side, probes, f)
	}
	fmt.Printf("%d tests, over at %s\n", len(turns), turns[len(turns)-1].at.Add(slot).UTC().Format(time.RFC3339))
	return run(ctx, p, *side, turns, f)
}

// report prints a table of the results of the Iran side, one line per test.
func report(in io.Reader, out io.Writer) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "engine\tround\tready s\tping\tping load\tdown 1\tdown 8\tfirst>last s\tup 8\tnew /100\tkept /8\tstop s\tCPU s\tMB\tway")
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		var r Result
		if err := json.Unmarshal(lines.Bytes(), &r); err != nil {
			return err
		}
		if !r.Connected {
			fmt.Fprintf(w, "%s\t%d\tnot connected\n", r.Engine, r.Round)
			continue
		}
		trend := "-"
		if n := len(r.DownEach); n > 1 {
			trend = fmt.Sprintf("%d>%d", r.DownEach[0], r.DownEach[n-1])
		}
		fmt.Fprintf(w, "%s\t%d\t%g\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%g\t%d\t%s\n", r.Engine, r.Round, r.ReadySec, num(r.Ping), num(r.PingLoad),
			num(r.DownOne), num(r.Down), trend, num(r.Up), num(float64(r.NewOK)), num(float64(r.UsersKept)), num(r.LongestStop), r.CPUSec, r.MemoryMB, r.Way)
	}
	if err := lines.Err(); err != nil {
		return err
	}
	return w.Flush()
}

func num(v float64) string {
	if v < 0 {
		return "-"
	}
	return fmt.Sprintf("%g", v)
}
