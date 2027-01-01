package dalan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"slices"
	"sync"
	"time"
)

const (
	fileCheck = 500 * time.Millisecond
	openAgain = 2 * time.Second
)

// File is what the process of a server's tunnels reads: every tunnel by its name.
type File struct {
	Tunnels map[string]Config `json:"tunnels"`
}

// Hub runs all the Dalan tunnels of one server, so that they can share ports and stand in for each other.
type Hub struct {
	ctx   context.Context
	doors *doors

	mu      sync.Mutex
	members map[string]*member
}

type member struct {
	cfg    Config
	tunnel *tunnel
	stop   context.CancelFunc
	done   chan struct{}
}

// NewHub makes a hub without tunnels; ctx ends all of them.
func NewHub(ctx context.Context) *Hub {
	return &Hub{ctx: ctx, doors: newDoors(), members: map[string]*member{}}
}

// Apply starts, changes and stops tunnels until those of configs run. One that did not change keeps its
// connections. A tunnel with a wrong configuration is left out and named in the error.
func (h *Hub) Apply(configs map[string]Config) error {
	h.mu.Lock()
	var ending []*member
	for name, m := range h.members {
		c, wanted := configs[name]
		if wanted && sameBut(m.cfg, c) {
			continue
		}
		delete(h.members, name)
		m.stop()
		ending = append(ending, m)
	}
	h.mu.Unlock()
	for _, m := range ending { // their ports have to be free before a changed one opens them again
		<-m.done
	}
	var errs []error
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, name := range slices.Sorted(maps.Keys(configs)) {
		c := configs[name].withDefaults()
		if m := h.members[name]; m != nil {
			m.cfg.Backups = c.Backups
			m.tunnel.backups.Store(&c.Backups)
			continue
		}
		if err := c.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			continue
		}
		h.start(name, c)
	}
	return errors.Join(errs...)
}

// sameBut says whether two configurations differ in nothing that needs a new start.
func sameBut(a, b Config) bool {
	b = b.withDefaults()
	a.Backups, b.Backups = nil, nil
	return reflect.DeepEqual(a, b)
}

// start needs h.mu.
func (h *Hub) start(name string, c Config) {
	ctx, stop := context.WithCancel(h.ctx)
	m := &member{cfg: c, stop: stop, done: make(chan struct{}), tunnel: newTunnel(name, c, h.doors, h.find)}
	h.members[name] = m
	go func() {
		defer close(m.done)
		for t := m.tunnel; ; {
			err := t.run(ctx)
			if ctx.Err() != nil {
				return
			}
			t.say("cannot start: " + err.Error())
			if c.Status != "" {
				writeStatus(c.Status, DalanStatus{At: time.Now().Unix(), Problem: err.Error(), OwnCertificate: c.OwnCertificate})
			}
			select {
			case <-ctx.Done():
				_ = os.Remove(c.Status)
				return
			case <-time.After(openAgain):
			}
			h.mu.Lock()
			t = newTunnel(name, c, h.doors, h.find)
			backups := m.cfg.Backups
			t.backups.Store(&backups)
			m.tunnel = t
			h.mu.Unlock()
		}
	}()
}

func (h *Hub) find(name string) *tunnel {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m := h.members[name]; m != nil {
		return m.tunnel
	}
	return nil
}

// Wait returns once every tunnel has ended, which needs the context of the hub to end first.
func (h *Hub) Wait() {
	h.mu.Lock()
	members := slices.Collect(maps.Values(h.members))
	h.mu.Unlock()
	for _, m := range members {
		<-m.done
	}
}

// Serve runs what the file at path describes until ctx ends: one end, or all tunnels of a server. Those follow
// the file when it changes.
func Serve(ctx context.Context, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if f.Tunnels == nil {
		c, err := Load(path)
		if err != nil {
			return err
		}
		return Run(ctx, c)
	}
	h := NewHub(ctx)
	defer h.Wait()
	apply := func() {
		if err := h.Apply(f.Tunnels); err != nil {
			fmt.Fprintln(os.Stderr, "dalan:", err)
		}
	}
	apply()
	tick := time.NewTicker(fileCheck)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		now, err := os.ReadFile(path)
		if err != nil || bytes.Equal(now, raw) {
			continue
		}
		next := File{}
		if json.Unmarshal(now, &next) != nil || next.Tunnels == nil { // half written
			continue
		}
		raw, f = now, next
		apply()
	}
}
