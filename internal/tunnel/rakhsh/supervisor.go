package rakhsh

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/engine"
)

// ErrNotInstalled means a Rakhsh tunnel exists but the engine binary is not on this server.
var ErrNotInstalled = errors.New("the Rakhsh engine is not installed on this server")

// NewSupervisor runs one Rakhsh process per enabled Rakhsh tunnel, with state kept in dir.
func NewSupervisor(binary, dir string) *engine.Supervisor {
	return &engine.Supervisor{
		Name: "Rakhsh", Binary: binary, Dir: dir,
		Wants: func(t model.ServerTunnel) bool { return t.Engine == model.TunnelEngineRakhsh },
		Render: func(t model.ServerTunnel) (string, error) {
			config, err := RenderConfig(t, ControlSocket(dir, t.FileName()))
			return config + certificateMark(t), err
		},
		Args:         func(config string) []string { return []string{"run", "-c", config} },
		NotInstalled: ErrNotInstalled,
		Leftovers:    func(dir, name string) []string { return []string{ControlSocket(dir, name)} },
	}
}

// certificateMark is a comment that changes with the certificate files: the engine reads them only when it
// starts, so a renewed certificate has to change the config for the supervisor to restart it.
func certificateMark(t model.ServerTunnel) string {
	if dials(t) {
		return ""
	}
	sum, read := sha256.New(), false
	for _, key := range []string{"cert_path", "key_path"} {
		path, _ := t.Options[key].(string)
		if data, err := os.ReadFile(path); err == nil {
			sum.Write(data)
			read = true
		}
	}
	if !read {
		return ""
	}
	return fmt.Sprintf("\n# certificate %x\n", sum.Sum(nil))
}
