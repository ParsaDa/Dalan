package dnstunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"reflect"
	"sync"
	"time"
)

const (
	fileCheck = time.Second
	// startAgain is the pause before a tunnel that could not start is tried again.
	startAgain = 10 * time.Second
)

// Serve runs the tunnels of a file until ctx ends, and follows the changes of the file.
func Serve(ctx context.Context, path string) error {
	raw, f, err := readFile(path)
	if err != nil {
		return err
	}
	h := newHub(ctx, defaultTiming)
	defer h.close()
	h.apply(f.Tunnels)
	tick := time.NewTicker(fileCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		now, next, err := readFile(path)
		if err != nil || bytes.Equal(now, raw) { // an error is a file that is half written
			continue
		}
		raw = now
		h.apply(next.Tunnels)
	}
}

func readFile(path string) ([]byte, File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, File{}, err
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, File{}, fmt.Errorf("%s: %w", path, err)
	}
	return raw, f, nil
}

// hub runs the tunnels of a server; the exits among them share the doors, one for each listen address.
type hub struct {
	ctx  context.Context
	stop context.CancelFunc
	pace timing
	runs map[string]*run

	mu    sync.Mutex
	doors map[string]*sharedDoor
}

type sharedDoor struct {
	*door
	users int
}

type run struct {
	cfg  Config
	stop context.CancelFunc
	done chan struct{}
}

func newHub(ctx context.Context, pace timing) *hub {
	ctx, stop := context.WithCancel(ctx)
	return &hub{ctx: ctx, stop: stop, pace: pace, runs: map[string]*run{}, doors: map[string]*sharedDoor{}}
}

// apply starts, stops and restarts only the tunnels whose settings changed.
func (h *hub) apply(tunnels map[string]Config) {
	for name, r := range h.runs {
		if c, ok := tunnels[name]; !ok || !reflect.DeepEqual(c, r.cfg) {
			r.stop()
			<-r.done
			delete(h.runs, name)
		}
	}
	for name, c := range tunnels {
		if h.runs[name] != nil {
			continue
		}
		ctx, stop := context.WithCancel(h.ctx)
		r := &run{cfg: c, stop: stop, done: make(chan struct{})}
		h.runs[name] = r
		go func() {
			defer close(r.done)
			h.run(ctx, c)
		}()
	}
}

func (h *hub) close() {
	h.stop()
	for _, r := range h.runs {
		<-r.done
	}
}

func (h *hub) run(ctx context.Context, c Config) {
	for ctx.Err() == nil {
		err := c.Validate()
		if err == nil {
			err = h.runOnce(ctx, c)
		}
		if ctx.Err() != nil {
			return
		}
		slog.Warn("DNS tunnel cannot start", "tunnel", c.Name, "error", err)
		_ = DNSStatus{Entry: c.Entry, Problem: err.Error()}.write(c.Status)
		wait(ctx, startAgain)
	}
}

// runOnce returns when the tunnel cannot start, or when ctx ends.
func (h *hub) runOnce(ctx context.Context, c Config) error {
	var end interface {
		status() DNSStatus
		Close()
	}
	if c.Entry {
		e, err := startEntry(ctx, c, h.pace)
		if err != nil {
			return err
		}
		end = e
	} else {
		d, leave, err := h.enter(c.Listen)
		if err != nil {
			return err
		}
		defer leave()
		e, err := startExit(ctx, c)
		if err != nil {
			return err
		}
		d.set(e, true)
		defer d.set(e, false)
		end = e
	}
	defer end.Close()
	h.report(ctx, c, end.status)
	return nil
}

func (h *hub) report(ctx context.Context, c Config, status func() DNSStatus) {
	tick := time.NewTicker(h.pace.statusEvery)
	defer tick.Stop()
	last, at := DNSStatus{}, time.Now()
	for {
		s := status()
		if gone := time.Since(at).Seconds(); gone > 0.1 {
			s.UpRate, s.DownRate = int64(float64(s.Up-last.Up)/gone), int64(float64(s.Down-last.Down)/gone)
		}
		last, at = s, time.Now()
		if err := s.write(c.Status); err != nil {
			slog.Warn("DNS tunnel status", "tunnel", c.Name, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// enter opens the port of an exit, or shares the one that another exit has open.
func (h *hub) enter(listen string) (*door, func(), error) {
	if listen == "" {
		listen = ":53"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	d := h.doors[listen]
	if d == nil {
		opened, err := openDoor(listen)
		if err != nil {
			return nil, nil, err
		}
		d = &sharedDoor{door: opened}
		h.doors[listen] = d
	}
	d.users++
	return d.door, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if d.users--; d.users == 0 {
			delete(h.doors, listen)
			d.Close()
		}
	}, nil
}
