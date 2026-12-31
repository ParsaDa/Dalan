package forwarder

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/engine"
)

// NewSupervisor runs one process of the engine per enabled tunnel that uses it, with state kept in dir.
func (e Engine) NewSupervisor(binary, dir string) *engine.Supervisor {
	sup := &engine.Supervisor{
		Name: e.Label, Binary: binary, Dir: dir, Ext: e.Ext,
		Wants: func(t model.ServerTunnel) bool { return t.Engine == e.ID },
		Render: func(t model.ServerTunnel) (string, error) {
			p, err := e.PlanFor(t, dir)
			if err != nil {
				return "", err
			}
			return e.Render(p)
		},
		Args:         e.Args,
		Together:     e.Together,
		Join:         e.Join,
		NotInstalled: errors.New(e.Label + " is not installed on this server"),
		Leftovers: func(dir, name string) []string {
			return []string{filepath.Join(dir, name+".crt"), filepath.Join(dir, name+".key"), DalanStatusFile(dir, name)}
		},
	}
	if e.ID == model.TunnelEngineDNS {
		sup.Leftovers = func(dir, name string) []string { return []string{DalanStatusFile(dir, name), dnsKnownFile(dir, name)} }
	}
	if e.Files != nil {
		sup.Files = func(t model.ServerTunnel) (map[string]string, error) {
			p, err := e.PlanFor(t, dir)
			if err != nil {
				return nil, err
			}
			return e.Files(p)
		}
	}
	if e.Env != nil {
		sup.Env = e.Env(dir)
	}
	if e.Before != nil {
		sup.Before = func(name string) []string { return e.Before(binary, name) }
	}
	if e.After != nil {
		sup.After = func(name string) []string { return e.After(binary, name) }
	}
	return sup
}

// socksGreeting offers password authentication, which is the only method the exit's relay inbound accepts.
var socksGreeting = []byte{5, 1, 2}

// RelayRTT sends a SOCKS5 greeting to the relay as the entry reaches it and reports how long the answer took. The
// answer comes from the exit's Xray, so it proves the whole path through the engine, not a local listener.
func RelayRTT(addr string, timeout time.Duration) (time.Duration, bool) {
	start := time.Now()
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(context.Background(), "tcp", addr)
	if err != nil {
		return 0, false
	}
	defer conn.Close()
	_ = conn.SetDeadline(start.Add(timeout))
	if _, err := conn.Write(socksGreeting); err != nil {
		return 0, false
	}
	reply := make([]byte, 2)
	if _, err := conn.Read(reply); err != nil || reply[0] != 5 {
		return 0, false
	}
	return max(time.Since(start), time.Microsecond), true
}

// AnswerHint says what to do when the exit's relay does not answer.
const AnswerHint = "the exit server does not answer through the tunnel. If this tunnel was made before Dalan 0.8.0, import its setup link again on the other server"

// Check says whether a tunnel end is up. The entry end proves it through its relay and reports the answer's
// delay; the exit end has no listener of its own to ask, so its running process is all there is to show.
func Check(t model.ServerTunnel, running func(name string) bool, timeout time.Duration) (time.Duration, bool) {
	if !running(t.FileName()) {
		return 0, false
	}
	if t.Role != model.TunnelRolePortal || t.RelayPort == 0 {
		return 0, true
	}
	dial, _ := RelayEndpoints(t)
	return RelayRTT(dial, timeout)
}

var errUnknownEngine = errors.New("unknown tunnel engine")

// Validate renders both ends of a tunnel the way the panels will run them, so a spec that cannot work is
// refused when it is made and not when an engine fails to start. Certificates go to a folder that is removed.
func Validate(t model.ServerTunnel) error {
	e, ok := ByID(t.Engine)
	if !ok {
		return fmt.Errorf("%w %q", errUnknownEngine, t.Engine)
	}
	dir, err := os.MkdirTemp("", "dalan-validate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, role := range []string{model.TunnelRolePortal, model.TunnelRoleBridge} {
		end := t
		end.Role = role
		p, err := e.PlanFor(end, dir)
		if err != nil {
			return err
		}
		if _, err := e.Render(p); err != nil {
			return err
		}
	}
	return nil
}
