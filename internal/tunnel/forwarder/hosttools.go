package forwarder

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
)

// hostInstaller installs the system tools an engine runs with (iptables, ip, bash) through the server's own
// package manager. One install runs at a time, in the background, so it can outlast the request that started it.
type hostInstaller struct {
	has   func(name string) bool
	run   func(ctx context.Context, env []string, name string, args ...string) ([]byte, error)
	wait  time.Duration
	limit time.Duration

	mu  sync.Mutex
	job *installJob
}

type installJob struct {
	done chan struct{}
	err  error
}

func (j *installJob) finished() bool {
	select {
	case <-j.done:
		return true
	default:
	}
	return false
}

// installWait fits inside the 10-second call a main panel makes to a node; installLimit stops a stuck mirror.
var hostTools = &hostInstaller{
	has: func(name string) bool { _, err := exec.LookPath(name); return err == nil },
	run: func(ctx context.Context, env []string, name string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = append(os.Environ(), env...)
		return cmd.CombinedOutput()
	},
	wait:  6 * time.Second,
	limit: 3 * time.Minute,
}

// packageManager installs with install+packages; manual is the shorter command the error tells a person to run.
type packageManager struct {
	name     string
	packages map[string]string
	install  []string
	manual   []string
	refresh  []string
	env      []string
}

var packageManagers = []packageManager{
	{
		name: "apt-get", packages: map[string]string{"ip": "iproute2"},
		install: []string{"apt-get", "install", "-y", "--no-install-recommends", "-o", "DPkg::Lock::Timeout=60"},
		manual:  []string{"apt-get", "install", "-y"},
		refresh: []string{"apt-get", "update", "-o", "Acquire::Retries=1", "-o", "Acquire::http::Timeout=20", "-o", "Acquire::https::Timeout=20"},
		env:     []string{"DEBIAN_FRONTEND=noninteractive"},
	},
	{name: "dnf", packages: map[string]string{"ip": "iproute"}, install: []string{"dnf", "install", "-y"}},
	{name: "yum", packages: map[string]string{"ip": "iproute"}, install: []string{"yum", "install", "-y"}},
	{name: "apk", packages: map[string]string{"ip": "iproute2"}, install: []string{"apk", "add", "--no-cache"}},
}

func (pm packageManager) packagesFor(tools []string) []string {
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		if pkg, ok := pm.packages[tool]; ok {
			out = append(out, pkg)
		} else {
			out = append(out, tool)
		}
	}
	return out
}

// ensure installs whichever of tools this server lacks. engine names who needs them in the error it returns.
func (h *hostInstaller) ensure(engine string, tools []string) error {
	missing := h.missing(tools)
	if len(missing) == 0 {
		return nil
	}
	need := fmt.Sprintf("%s needs %s on this server", engine, strings.Join(missing, " and "))
	pm, ok := h.manager()
	if !ok {
		return fmt.Errorf("%s, and it has no apt-get, dnf, yum or apk to install it with; install it by hand", need)
	}
	h.mu.Lock()
	job := h.job
	if job == nil || (job.finished() && job.err == nil) {
		job = h.start(pm, missing)
		h.job = job
	}
	h.mu.Unlock()

	select {
	case <-job.done:
	case <-time.After(h.wait):
		return fmt.Errorf("%s; it is being installed with %s now, so try again in a minute", need, pm.name)
	}
	h.mu.Lock()
	if h.job == job && job.err != nil {
		h.job = nil
	}
	h.mu.Unlock()
	if job.err != nil {
		manual := pm.manual
		if manual == nil {
			manual = pm.install
		}
		manual = append(slices.Clone(manual), pm.packagesFor(missing)...)
		return fmt.Errorf("%s, and installing it with %s failed (the server may have no internet or no reachable package mirror): %w. Run %q on the server, then try again",
			need, pm.name, job.err, strings.Join(manual, " "))
	}
	if still := h.missing(tools); len(still) > 0 {
		return fmt.Errorf("%s needs %s on this server, and it is still missing after installing it with %s", engine, strings.Join(still, " and "), pm.name)
	}
	return nil
}

func (h *hostInstaller) missing(tools []string) []string {
	var out []string
	for _, tool := range tools {
		if !h.has(tool) {
			out = append(out, tool)
		}
	}
	return out
}

func (h *hostInstaller) manager() (packageManager, bool) {
	for _, pm := range packageManagers {
		if h.has(pm.name) {
			return pm, true
		}
	}
	return packageManager{}, false
}

func (h *hostInstaller) start(pm packageManager, tools []string) *installJob {
	job := &installJob{done: make(chan struct{})}
	go func() {
		defer close(job.done)
		ctx, cancel := context.WithTimeout(context.Background(), h.limit)
		defer cancel()
		job.err = h.install(ctx, pm, pm.packagesFor(tools))
	}()
	return job
}

// install runs the package manager; apt-get's lists are often missing or stale on a fresh server, so a
// failed apt-get install refreshes them and tries once more.
func (h *hostInstaller) install(ctx context.Context, pm packageManager, pkgs []string) error {
	cmd := append(slices.Clone(pm.install), pkgs...)
	err := h.runOne(ctx, pm, cmd)
	if err == nil || pm.refresh == nil {
		return err
	}
	if rerr := h.runOne(ctx, pm, pm.refresh); rerr != nil {
		return rerr
	}
	return h.runOne(ctx, pm, cmd)
}

func (h *hostInstaller) runOne(ctx context.Context, pm packageManager, cmd []string) error {
	out, err := h.run(ctx, pm.env, cmd[0], cmd[1:]...)
	if err != nil {
		if detail := lastLines(string(out), 2); detail != "" {
			return errors.New(detail)
		}
		return err
	}
	return nil
}

func lastLines(out string, n int) string {
	var lines []string
	for _, line := range strings.Split(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	detail := strings.Join(lines, " ")
	if len(detail) > 300 {
		detail = detail[:300] + "..."
	}
	return detail
}
