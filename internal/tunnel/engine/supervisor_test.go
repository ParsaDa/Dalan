package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// recordingEngine writes its arguments and one environment variable to a file in its config's directory, then waits.
func recordingEngine(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine")
	script := "#!/bin/sh\necho \"$* ENV=$ENGINE_TEST\" > \"$(dirname \"$2\")/started.log\"\nexec sleep 600\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func startedLog(t *testing.T, dir string) string {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if raw, err := os.ReadFile(filepath.Join(dir, "started.log")); err == nil && len(raw) > 0 {
			return strings.TrimSpace(string(raw))
		}
	}
	t.Fatal("the engine never started")
	return ""
}

func newTestSupervisor(t *testing.T, ext string, env []string) *Supervisor {
	t.Helper()
	s := &Supervisor{
		Name: "Test", Binary: recordingEngine(t), Dir: t.TempDir(), Ext: ext, Env: env,
		Wants:        func(model.ServerTunnel) bool { return true },
		Render:       func(model.ServerTunnel) (string, error) { return "config", nil },
		Args:         func(config string) []string { return []string{"-f", config} },
		NotInstalled: os.ErrNotExist,
	}
	t.Cleanup(s.StopAll)
	return s
}

func TestSupervisorUsesTheConfiguredSuffixAndEnvironment(t *testing.T) {
	s := newTestSupervisor(t, ".torrc", []string{"ENGINE_TEST=hello"})
	if err := s.Reconcile([]model.ServerTunnel{{Name: "a", Enable: true}}); err != nil {
		t.Fatal(err)
	}
	want := "-f " + filepath.Join(s.Dir, "a.torrc") + " ENV=hello"
	if got := startedLog(t, s.Dir); got != want {
		t.Fatalf("engine was started as %q, want %q", got, want)
	}
}

func TestSupervisorKeepsTomlAndTheInheritedEnvironmentByDefault(t *testing.T) {
	t.Setenv("ENGINE_TEST", "inherited")
	s := newTestSupervisor(t, "", nil)
	if err := s.Reconcile([]model.ServerTunnel{{Name: "a", Enable: true}}); err != nil {
		t.Fatal(err)
	}
	want := "-f " + filepath.Join(s.Dir, "a.toml") + " ENV=inherited"
	if got := startedLog(t, s.Dir); got != want {
		t.Fatalf("engine was started as %q, want %q", got, want)
	}
}

func TestRunningFollowsTheDesiredSet(t *testing.T) {
	s := newTestSupervisor(t, "", nil)
	if s.Running("a") {
		t.Fatal("a never started, yet Running says so")
	}
	if err := s.Reconcile([]model.ServerTunnel{{Name: "a", Enable: true}}); err != nil {
		t.Fatal(err)
	}
	if !s.Running("a") {
		t.Fatal("a started, yet Running says not")
	}
	if err := s.Reconcile(nil); err != nil {
		t.Fatal(err)
	}
	if s.Running("a") {
		t.Fatal("a was removed, yet Running still says so")
	}
}

func hookLog(dir string) string { return filepath.Join(dir, "hooks.log") }

func readHookLog(t *testing.T, dir string, want int) []string {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		raw, _ := os.ReadFile(hookLog(dir))
		if lines := strings.Fields(string(raw)); len(lines) >= want {
			return lines
		}
	}
	raw, _ := os.ReadFile(hookLog(dir))
	t.Fatalf("hook log has %q, want %d entries", raw, want)
	return nil
}

func logHook(dir, word string) func(name string) []string {
	return func(name string) []string {
		return []string{"sh", "-c", "echo " + word + "-" + name + " >> " + hookLog(dir) + "; echo CT=$CT_TEST >> " + hookLog(dir)}
	}
}

func TestSupervisorRunsTheBeforeHookAheadOfTheEngineAndTheAfterHookOnStop(t *testing.T) {
	s := newTestSupervisor(t, ".env", []string{"CT_TEST=x"})
	s.Before, s.After = logHook(s.Dir, "up"), logHook(s.Dir, "down")
	if err := s.Reconcile([]model.ServerTunnel{{Name: "a", Enable: true}}); err != nil {
		t.Fatal(err)
	}
	startedLog(t, s.Dir)
	if got := readHookLog(t, s.Dir, 2); got[0] != "up-a" || got[1] != "CT=x" {
		t.Fatalf("before hook ran as %v, want up-a with the supervisor's environment", got)
	}
	s.StopAll()
	if got := readHookLog(t, s.Dir, 4); got[2] != "down-a" {
		t.Fatalf("after hook ran as %v, want down-a once the engine stopped", got)
	}
}

func TestSupervisorDoesNotStartAnEngineWhoseBeforeHookFails(t *testing.T) {
	s := newTestSupervisor(t, ".env", nil)
	s.Before = func(string) []string { return []string{"sh", "-c", "echo no interface >&2; exit 3"} }
	err := s.Reconcile([]model.ServerTunnel{{Name: "a", Enable: true}})
	if err == nil || !strings.Contains(err.Error(), "no interface") {
		t.Fatalf("Reconcile returned %v, want the hook's own output in the error", err)
	}
	if s.Running("a") {
		t.Fatal("the engine runs although its interface could not be made")
	}
	if _, statErr := os.Stat(filepath.Join(s.Dir, "started.log")); statErr == nil {
		t.Fatal("the engine process was started")
	}
}

// pidOf reads the pid the engine process of a tunnel runs under.
func pidOf(t *testing.T, s *Supervisor, name string) int {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.processes[name]
	if !ok {
		t.Fatalf("no engine process for %q", name)
	}
	return p.cmd.Process.Pid
}

func TestRestartReplacesTheRunningEngineEvenWhenItsConfigIsUnchanged(t *testing.T) {
	s := newTestSupervisor(t, "", nil)
	tunnels := []model.ServerTunnel{{Name: "a", Enable: true}}
	if err := s.Reconcile(tunnels); err != nil {
		t.Fatal(err)
	}
	before := pidOf(t, s, "a")
	if err := s.Restart(tunnels); err != nil {
		t.Fatal(err)
	}
	if after := pidOf(t, s, "a"); after == before {
		t.Fatalf("pid is still %d, want a new process", before)
	}
}

func TestStopAllThenReconcileBringsStoppedEnginesBack(t *testing.T) {
	s := newTestSupervisor(t, "", nil)
	tunnels := []model.ServerTunnel{{Name: "a", Enable: true}}
	if err := s.Reconcile(tunnels); err != nil {
		t.Fatal(err)
	}
	s.StopAll()
	if s.Running("a") {
		t.Fatal("the engine runs after StopAll")
	}
	if err := s.Reconcile(tunnels); err != nil {
		t.Fatal(err)
	}
	if !s.Running("a") {
		t.Fatal("Reconcile did not start the stopped engine again")
	}
}

// A process for all tunnels reads one file and follows it, so a change must reach the file and never the process.
func TestSupervisorKeepsOneProcessForAllTunnelsAcrossChanges(t *testing.T) {
	s := newTestSupervisor(t, ".json", nil)
	s.Render = func(t model.ServerTunnel) (string, error) { return t.Name + ":" + t.Address, nil }
	s.Files = func(t model.ServerTunnel) (map[string]string, error) {
		return map[string]string{".key": "key of " + t.Name}, nil
	}
	s.Leftovers = func(dir, name string) []string { return []string{filepath.Join(dir, name+".status")} }
	s.Together = "all"
	s.Join = func(tunnels []model.ServerTunnel, rendered map[string]string) (string, error) {
		var out []string
		for _, t := range tunnels {
			out = append(out, rendered[t.FileName()])
		}
		return strings.Join(out, " "), nil
	}
	file := func(name string) string {
		raw, _ := os.ReadFile(filepath.Join(s.Dir, name))
		return string(raw)
	}
	reconcile := func(tunnels ...model.ServerTunnel) {
		t.Helper()
		if err := s.Reconcile(tunnels); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "a.json"), []byte("of an older version"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, b := model.ServerTunnel{Name: "a", Enable: true, Address: "1"}, model.ServerTunnel{Name: "b", Enable: true, Address: "1"}
	reconcile(a)
	if got := startedLog(t, s.Dir); !strings.Contains(got, "all.json") {
		t.Fatalf("started as %q, want the shared file", got)
	}
	if file("a.json") != "" {
		t.Fatal("the file of its own that an older version wrote still holds the secret")
	}
	process := s.processes["all"]
	reconcile(a, b)
	b.Address = "2"
	reconcile(a, b)
	if got := file("all.json"); got != "a:1 b:2" || !s.Running("a") || !s.Running("b") {
		t.Fatalf("file %q, a runs %v, b runs %v", got, s.Running("a"), s.Running("b"))
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "b.status"), []byte("up"), 0o600); err != nil {
		t.Fatal(err)
	}
	reconcile(a)
	if got := file("all.json"); got != "a:1" || s.Running("b") || file("b.key")+file("b.status") != "" || file("a.key") != "key of a" {
		t.Fatalf("after b went: file %q, b runs %v, its files %q", got, s.Running("b"), file("b.key")+file("b.status"))
	}
	if s.processes["all"] != process {
		t.Fatal("the process was started again, which cuts every user of every tunnel")
	}
	reconcile()
	if s.Running("a") || file("all.json") != "" {
		t.Fatal("the process outlived its last tunnel")
	}
}
