package forwarder

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHost is a server whose commands and package manager the installer drives; installing adds the tools.
type fakeHost struct {
	mu       sync.Mutex
	tools    []string
	packages map[string][]string
	fail     map[string]string
	calls    []string
	gate     chan struct{}
}

func (h *fakeHost) has(name string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Contains(h.tools, name)
}

func (h *fakeHost) run(_ context.Context, env []string, name string, args ...string) ([]byte, error) {
	if h.gate != nil {
		<-h.gate
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	line := strings.Join(append([]string{name}, args...), " ")
	if name == "apt-get" && !slices.Contains(env, "DEBIAN_FRONTEND=noninteractive") {
		return nil, errors.New("apt-get ran without DEBIAN_FRONTEND=noninteractive and would ask questions")
	}
	h.calls = append(h.calls, line)
	if out, ok := h.fail[line]; ok {
		delete(h.fail, line)
		return []byte(out), errors.New("exit status 100")
	}
	for pkg, tools := range h.packages {
		if strings.Contains(line, " "+pkg) && !strings.Contains(line, " update") {
			h.tools = append(h.tools, tools...)
		}
	}
	return nil, nil
}

func (h *fakeHost) installer() *hostInstaller {
	return &hostInstaller{has: h.has, run: h.run, wait: time.Second, limit: time.Minute}
}

const aptIptables = "apt-get install -y --no-install-recommends -o DPkg::Lock::Timeout=60 iptables"

func TestHostInstallerInstallsWhatIsMissingWithTheServersPackageManager(t *testing.T) {
	cases := []struct {
		name  string
		host  *fakeHost
		tools []string
		calls []string
	}{
		{
			"debian, package lists present",
			&fakeHost{tools: []string{"apt-get", "ip"}, packages: map[string][]string{"iptables": {"iptables"}}},
			[]string{"ip", "iptables"},
			[]string{aptIptables},
		},
		{
			"debian with stale package lists refreshes them and tries again",
			&fakeHost{
				tools: []string{"apt-get"}, packages: map[string][]string{"iptables": {"iptables"}},
				fail: map[string]string{aptIptables: "E: Unable to locate package iptables"},
			},
			[]string{"iptables"},
			[]string{aptIptables, "apt-get update -o Acquire::Retries=1 -o Acquire::http::Timeout=20 -o Acquire::https::Timeout=20", aptIptables},
		},
		{
			"rocky names the ip command's package iproute",
			&fakeHost{tools: []string{"dnf", "yum"}, packages: map[string][]string{"iproute": {"ip"}, "iptables": {"iptables"}}},
			[]string{"ip", "iptables"},
			[]string{"dnf install -y iproute iptables"},
		},
		{
			"centos 7 has only yum",
			&fakeHost{tools: []string{"yum"}, packages: map[string][]string{"iptables": {"iptables"}}},
			[]string{"iptables"},
			[]string{"yum install -y iptables"},
		},
		{
			"alpine also lacks bash",
			&fakeHost{tools: []string{"apk"}, packages: map[string][]string{"bash": {"bash"}, "iproute2": {"ip"}}},
			[]string{"bash", "ip"},
			[]string{"apk add --no-cache bash iproute2"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.host.installer().ensure("C-Tunnel", c.tools); err != nil {
				t.Fatalf("ensure = %v, want the tools installed", err)
			}
			if !slices.Equal(c.host.calls, c.calls) {
				t.Fatalf("ran %q, want %q", c.host.calls, c.calls)
			}
		})
	}
}

func TestHostInstallerRunsNothingWhenTheToolsAreThere(t *testing.T) {
	host := &fakeHost{tools: []string{"apt-get", "ip", "iptables"}}
	if err := host.installer().ensure("C-Tunnel", []string{"ip", "iptables"}); err != nil {
		t.Fatal(err)
	}
	if len(host.calls) != 0 {
		t.Fatalf("ran %q on a server that has everything", host.calls)
	}
}

func TestHostInstallerExplainsAFailedInstallOnAServerWithNoInternet(t *testing.T) {
	update := "apt-get update -o Acquire::Retries=1 -o Acquire::http::Timeout=20 -o Acquire::https::Timeout=20"
	host := &fakeHost{tools: []string{"apt-get", "ip"}, fail: map[string]string{
		aptIptables: "E: Unable to locate package iptables",
		update:      "Err:1 http://archive.ubuntu.com/ubuntu noble InRelease\n  Temporary failure resolving 'archive.ubuntu.com'\n",
	}}
	err := host.installer().ensure("C-Tunnel", []string{"ip", "iptables"})
	if err == nil {
		t.Fatal("ensure passed although the install failed")
	}
	for _, want := range []string{
		"C-Tunnel needs iptables on this server", "apt-get", "Temporary failure resolving 'archive.ubuntu.com'",
		"apt-get install -y iptables",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not say %q", err, want)
		}
	}
}

func TestHostInstallerTriesAgainAfterAFailure(t *testing.T) {
	host := &fakeHost{
		tools: []string{"yum"}, packages: map[string][]string{"iptables": {"iptables"}},
		fail: map[string]string{"yum install -y iptables": "Cannot find a valid baseurl for repo: base/7/x86_64"},
	}
	inst := host.installer()
	if err := inst.ensure("C-Tunnel", []string{"iptables"}); err == nil || !strings.Contains(err.Error(), "valid baseurl") {
		t.Fatalf("first ensure = %v, want the yum failure", err)
	}
	if err := inst.ensure("C-Tunnel", []string{"iptables"}); err != nil {
		t.Fatalf("second ensure = %v, want a fresh install that works", err)
	}
}

func TestHostInstallerWithoutAPackageManagerSaysWhatToInstall(t *testing.T) {
	host := &fakeHost{tools: []string{"ip"}}
	err := host.installer().ensure("C-Tunnel", []string{"ip", "iptables"})
	if err == nil || !strings.Contains(err.Error(), "C-Tunnel needs iptables on this server") ||
		!strings.Contains(err.Error(), "apt-get, dnf, yum or apk") {
		t.Fatalf("ensure = %v, want the missing tool and the package managers named", err)
	}
	if len(host.calls) != 0 {
		t.Fatalf("ran %q with no package manager", host.calls)
	}
}

// A slow install must not outlive the request that asked for it, so the caller is told to try again.
func TestHostInstallerReportsASlowInstallAndFinishesItInTheBackground(t *testing.T) {
	host := &fakeHost{tools: []string{"apk"}, packages: map[string][]string{"iptables": {"iptables"}}, gate: make(chan struct{})}
	inst := host.installer()
	inst.wait = 10 * time.Millisecond
	err := inst.ensure("C-Tunnel", []string{"iptables"})
	if err == nil || !strings.Contains(err.Error(), "being installed") || !strings.Contains(err.Error(), "again in a minute") {
		t.Fatalf("ensure = %v, want the caller told the install is still running", err)
	}
	if err := inst.ensure("C-Tunnel", []string{"iptables"}); err == nil || !strings.Contains(err.Error(), "being installed") {
		t.Fatalf("a second ensure during the install = %v, want it still running", err)
	}
	close(host.gate)
	inst.wait = time.Second
	if err := inst.ensure("C-Tunnel", []string{"iptables"}); err != nil {
		t.Fatalf("ensure after the install finished = %v", err)
	}
	if len(host.calls) != 1 {
		t.Fatalf("ran %q, want one install shared by every caller", host.calls)
	}
}
