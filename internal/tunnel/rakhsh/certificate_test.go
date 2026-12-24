package rakhsh

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// The supervisor restarts an engine when its config changes, and Rakhsh reads its certificate only at start.
func TestARenewedCertificateChangesTheConfigOfTheListeningEndOnly(t *testing.T) {
	cert := filepath.Join(t.TempDir(), "cert.pem")
	render := NewSupervisor("rakhsh", t.TempDir()).Render
	for role, want := range map[string]bool{model.TunnelRolePortal: true, model.TunnelRoleBridge: false} {
		tun := portalTunnel()
		if role == model.TunnelRoleBridge {
			tun = bridgeTunnel()
		}
		tun.Options["cert_path"], tun.Options["key_path"] = cert, cert
		var configs [3]string
		for i, content := range []string{"first", "first", "renewed"} {
			if err := os.WriteFile(cert, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			var err error
			if configs[i], err = render(tun); err != nil {
				t.Fatal(err)
			}
		}
		if configs[0] != configs[1] {
			t.Errorf("%s: the config changed although the certificate did not", role)
		}
		if changed := configs[1] != configs[2]; changed != want {
			t.Errorf("%s: config changed after the renewal = %v, want %v", role, changed, want)
		}
	}
}
