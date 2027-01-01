package engine

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

const (
	defaultRestartDelay = 3 * time.Second
	stopGrace           = 5 * time.Second
	hookTimeout         = 90 * time.Second
)

type process struct {
	cmd    *exec.Cmd
	config string
	// files are the further files by their whole name; tunnels are the tunnels this process runs, by file name.
	files   map[string]string
	tunnels map[string]string
	exited  chan struct{}
	output  *outputLog
}

// Supervisor keeps one engine process running per tunnel it wants, restarting a crashed one.
type Supervisor struct {
	// Name is the engine as the panel log and errors call it, such as "BackPack".
	Name         string
	Binary       string
	Dir          string
	RestartDelay time.Duration
	// LogLine receives each line an engine prints; nil sends it to the panel log.
	LogLine func(tunnel, line string)
	// Wants says whether a tunnel row is one this engine runs; disabled rows are skipped before it is asked.
	Wants func(model.ServerTunnel) bool
	// Render writes the configuration file of a tunnel; Args turns that file's path into the command line.
	Render func(model.ServerTunnel) (string, error)
	Args   func(configPath string) []string
	// Files are further files a tunnel's configuration names, by the suffix they get after the tunnel's name.
	// A change in one is written in place without a restart, because the engine reloads it.
	Files func(model.ServerTunnel) (map[string]string, error)
	// NotInstalled is what Reconcile returns when tunnels are wanted but Binary is missing.
	NotInstalled error
	// Leftovers lists the files an engine writes for a tunnel besides its configuration; they go when it stops.
	Leftovers func(dir, name string) []string
	// Ext is the suffix of the configuration file, ".toml" when empty. Env is extra environment for the process.
	Ext string
	Env []string
	// Before and After give the command line that sets up and tears down what an engine needs around its
	// process, such as a network interface; nil means none. Before failing keeps the engine from starting.
	Before, After func(name string) []string
	// Together names the one process that runs all tunnels of an engine; empty means a process for each. Join
	// makes its file from the rendered ones, and the process follows that file by itself when it changes.
	Together string
	Join     func(tunnels []model.ServerTunnel, rendered map[string]string) (string, error)

	mu        sync.Mutex
	processes map[string]*process
}

func (s *Supervisor) configPath(name string) string {
	ext := s.Ext
	if ext == "" {
		ext = ".toml"
	}
	return filepath.Join(s.Dir, name+ext)
}

// Running reports whether the engine process for a tunnel is up right now.
func (s *Supervisor) Running(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.processes {
		if _, ok := p.tunnels[name]; ok {
			return true
		}
	}
	return false
}

// wanted is a process as the tunnels ask for it.
type wanted struct {
	config         string
	files, tunnels map[string]string
}

func (s *Supervisor) label(p map[string]string) string {
	return strings.Join(slices.Sorted(maps.Values(p)), ", ")
}

func (s *Supervisor) removeLeftovers(name string) {
	if s.Leftovers == nil {
		return
	}
	for _, path := range s.Leftovers(s.Dir, name) {
		_ = os.Remove(path)
	}
}

// plan renders the tunnels this engine runs into the processes they need, leaving out what cannot be rendered.
func (s *Supervisor) plan(tunnels []model.ServerTunnel) (map[string]*wanted, error) {
	plan := map[string]*wanted{}
	rendered := map[string]string{}
	var together []model.ServerTunnel
	var firstErr error
	keep := func(err error) {
		if firstErr == nil {
			firstErr = err
		}
	}
	for _, t := range tunnels {
		if !t.Enable || !s.Wants(t) {
			continue
		}
		file := t.FileName()
		config, err := s.Render(t)
		var extra map[string]string
		if err == nil && s.Files != nil {
			extra, err = s.Files(t)
		}
		if err != nil {
			keep(err)
			continue
		}
		name := file
		if s.Together != "" {
			name, rendered[file] = s.Together, config
			together = append(together, t)
		}
		w := plan[name]
		if w == nil {
			w = &wanted{config: config, files: map[string]string{}, tunnels: map[string]string{}}
			plan[name] = w
		}
		w.tunnels[file] = t.Name
		for suffix, content := range extra {
			w.files[file+suffix] = content
		}
	}
	if len(together) > 0 {
		joined, err := s.Join(together, rendered)
		if err != nil {
			keep(err)
			delete(plan, s.Together)
			return plan, firstErr
		}
		plan[s.Together].config = joined
	}
	return plan, firstErr
}

// Reconcile starts, restarts and stops engines until the running set matches the given tunnels.
func (s *Supervisor) Reconcile(tunnels []model.ServerTunnel) error {
	desired, firstErr := s.plan(tunnels)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.processes == nil {
		s.processes = map[string]*process{}
	}
	for name, p := range s.processes {
		w, ok := desired[name]
		if !ok || w.config != p.config && s.Together == "" {
			s.stopLocked(name, p)
			if !ok {
				_ = os.Remove(s.configPath(name))
			}
		}
		for file := range p.files {
			if ok {
				if _, kept := w.files[file]; kept {
					continue
				}
			}
			path := filepath.Join(s.Dir, file)
			_ = os.Remove(path)
			if dir := filepath.Dir(path); dir != filepath.Clean(s.Dir) {
				_ = os.Remove(dir) // refuses while another file is left in it
			}
		}
	}
	if len(desired) == 0 {
		return firstErr
	}
	if _, err := os.Stat(s.Binary); err != nil {
		return s.NotInstalled
	}
	for name, w := range desired {
		var err error
		if p, running := s.processes[name]; running {
			err = s.follow(name, p, w)
		} else {
			err = s.startLocked(name, w)
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// follow writes what changed for a process that goes on running and picks it up by itself.
func (s *Supervisor) follow(name string, p *process, w *wanted) error {
	if !maps.Equal(p.files, w.files) {
		if err := s.writeFiles(w.files); err != nil {
			return err
		}
		p.files = w.files
	}
	if p.config == w.config {
		return nil
	}
	if err := s.writeConfig(name, w); err != nil {
		return err
	}
	gone := maps.Clone(p.tunnels)
	maps.DeleteFunc(gone, func(file, _ string) bool { _, kept := w.tunnels[file]; return kept })
	p.config, p.tunnels = w.config, w.tunnels
	for file := range gone {
		s.removeLeftovers(file)
	}
	return nil
}

// writeConfig writes the file of a process. It holds secrets, so it is owner-only before the engine reads it.
func (s *Supervisor) writeConfig(name string, w *wanted) error {
	path := s.configPath(name)
	if err := os.WriteFile(path+".new", []byte(w.config), 0o600); err != nil {
		return err
	}
	if s.Together != "" {
		for file := range w.tunnels { // an earlier version gave each tunnel a file of its own
			_ = os.Remove(s.configPath(file))
		}
	}
	return os.Rename(path+".new", path)
}

// runHook runs one hook command to the end and returns what it printed when it fails.
func (s *Supervisor) runHook(hook func(name string) []string, name string) error {
	if hook == nil {
		return nil
	}
	argv := hook(name)
	ctx, cancel := context.WithTimeout(context.Background(), hookTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = s.Dir
	if len(s.Env) > 0 {
		cmd.Env = append(os.Environ(), s.Env...)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s setup for tunnel %q failed: %w: %s", s.Name, name, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// writeFiles replaces each file whole, so an engine never reads a certificate that is half written.
func (s *Supervisor) writeFiles(files map[string]string) error {
	for file, content := range files {
		path := filepath.Join(s.Dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path+".new", []byte(content), 0o600); err != nil {
			return err
		}
		if err := os.Rename(path+".new", path); err != nil {
			return err
		}
	}
	return nil
}

func (s *Supervisor) startLocked(name string, w *wanted) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	if err := s.writeFiles(w.files); err != nil {
		return err
	}
	if err := s.writeConfig(name, w); err != nil {
		return err
	}
	// The engine outlives any one request; it is stopped by signal, not by a context.
	// cmd.Dir is set, so a relative engine path such as the default "bin/backpack" would be looked up inside Dir.
	binary, err := filepath.Abs(s.Binary)
	if err != nil {
		return err
	}
	if err := s.runHook(s.Before, name); err != nil {
		_ = s.runHook(s.After, name)
		return err
	}
	cmd := exec.CommandContext(context.Background(), binary, s.Args(s.configPath(name))...)
	cmd.Dir = s.Dir
	if len(s.Env) > 0 {
		cmd.Env = append(os.Environ(), s.Env...)
	}
	output := s.outputFor(s.label(w.tunnels))
	if s.Together != "" { // its lines name the tunnel they are about
		output = s.outputFor("tunnels")
	}
	cmd.Stdout, cmd.Stderr = output, output
	if err := cmd.Start(); err != nil {
		_ = s.runHook(s.After, name)
		return fmt.Errorf("start %s for tunnel %q: %w", s.Name, s.label(w.tunnels), err)
	}
	p := &process{cmd: cmd, config: w.config, files: w.files, tunnels: w.tunnels, exited: make(chan struct{}), output: output}
	s.processes[name] = p
	go s.watch(name, p)
	return nil
}

// watch restarts an engine that exited by itself; one stopped on purpose is no longer the current one.
func (s *Supervisor) watch(name string, p *process) {
	err := p.cmd.Wait()
	close(p.exited)

	delay := s.RestartDelay
	if delay <= 0 {
		delay = defaultRestartDelay
	}
	time.Sleep(delay)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.processes[name] != p {
		return
	}
	logger.Warningf("%s engine for tunnel %q exited (%v); starting it again. Last output: %s", s.Name, s.label(p.tunnels), err, p.output.finish())
	delete(s.processes, name)
	if err := s.runHook(s.After, name); err != nil {
		logger.Warningf("%v", err)
	}
	if err := s.startLocked(name, &wanted{p.config, p.files, p.tunnels}); err != nil {
		logger.Warningf("%s engine for tunnel %q could not be restarted: %v", s.Name, s.label(p.tunnels), err)
	}
}

func (s *Supervisor) stopLocked(name string, p *process) {
	delete(s.processes, name)
	// A stopped engine's status goes stale at once and would read as connected for a while.
	defer func() {
		for file := range p.tunnels {
			s.removeLeftovers(file)
		}
	}()
	_ = p.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-p.exited:
	case <-time.After(stopGrace):
		_ = p.cmd.Process.Kill()
		<-p.exited
	}
	if err := s.runHook(s.After, name); err != nil {
		logger.Warningf("%v", err)
	}
}

// StopAll stops every engine and leaves their configuration on disk for the next start.
func (s *Supervisor) StopAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, p := range s.processes {
		s.stopLocked(name, p)
	}
}

// Restart stops every engine and starts the ones the given tunnels want, even when their configuration is unchanged.
func (s *Supervisor) Restart(tunnels []model.ServerTunnel) error {
	s.StopAll()
	return s.Reconcile(tunnels)
}
