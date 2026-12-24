package engine

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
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
	files  map[string]string
	exited chan struct{}
	output *outputLog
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
	_, ok := s.processes[name]
	return ok
}

func (s *Supervisor) removeLeftovers(name string) {
	if s.Leftovers == nil {
		return
	}
	for _, path := range s.Leftovers(s.Dir, name) {
		_ = os.Remove(path)
	}
}

// Reconcile starts, restarts and stops engines until the running set matches the given tunnels.
func (s *Supervisor) Reconcile(tunnels []model.ServerTunnel) error {
	desired := map[string]string{}
	files := map[string]map[string]string{}
	var firstErr error
	for _, t := range tunnels {
		if !t.Enable || !s.Wants(t) {
			continue
		}
		rendered, err := s.Render(t)
		if err == nil && s.Files != nil {
			files[t.Name], err = s.Files(t)
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		desired[t.Name] = rendered
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.processes == nil {
		s.processes = map[string]*process{}
	}
	for name, p := range s.processes {
		if rendered, ok := desired[name]; !ok || rendered != p.config {
			s.stopLocked(name, p)
			if !ok {
				_ = os.Remove(s.configPath(name))
			}
			for suffix := range p.files {
				if _, kept := files[name][suffix]; !kept {
					path := filepath.Join(s.Dir, name+suffix)
					_ = os.Remove(path)
					if dir := filepath.Dir(path); dir != filepath.Clean(s.Dir) {
						_ = os.Remove(dir) // refuses while another file is left in it
					}
				}
			}
		}
	}
	if len(desired) == 0 {
		return firstErr
	}
	if _, err := os.Stat(s.Binary); err != nil {
		return s.NotInstalled
	}
	for name, rendered := range desired {
		if p, running := s.processes[name]; running {
			if !maps.Equal(p.files, files[name]) {
				if err := s.writeFiles(name, files[name]); err != nil && firstErr == nil {
					firstErr = err
				}
				p.files = files[name]
			}
			continue
		}
		if err := s.startLocked(name, rendered, files[name]); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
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
func (s *Supervisor) writeFiles(name string, files map[string]string) error {
	for suffix, content := range files {
		path := filepath.Join(s.Dir, name+suffix)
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

func (s *Supervisor) startLocked(name, rendered string, files map[string]string) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	if err := s.writeFiles(name, files); err != nil {
		return err
	}
	// The file holds the tunnel's secrets, so it is written owner-only before the engine ever reads it.
	if err := os.WriteFile(s.configPath(name), []byte(rendered), 0o600); err != nil {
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
	output := s.outputFor(name)
	cmd.Stdout, cmd.Stderr = output, output
	if err := cmd.Start(); err != nil {
		_ = s.runHook(s.After, name)
		return fmt.Errorf("start %s for tunnel %q: %w", s.Name, name, err)
	}
	p := &process{cmd: cmd, config: rendered, files: files, exited: make(chan struct{}), output: output}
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
	logger.Warningf("%s engine for tunnel %q exited (%v); starting it again. Last output: %s", s.Name, name, err, p.output.finish())
	delete(s.processes, name)
	if err := s.runHook(s.After, name); err != nil {
		logger.Warningf("%v", err)
	}
	if err := s.startLocked(name, p.config, p.files); err != nil {
		logger.Warningf("%s engine for tunnel %q could not be restarted: %v", s.Name, name, err)
	}
}

func (s *Supervisor) stopLocked(name string, p *process) {
	delete(s.processes, name)
	// A stopped engine's status goes stale at once and would read as connected for a while.
	defer s.removeLeftovers(name)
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
