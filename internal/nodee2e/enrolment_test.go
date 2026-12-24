package nodee2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

type nodeRow struct {
	Id                  int    `json:"id"`
	Name                string `json:"name"`
	Address             string `json:"address"`
	Port                int    `json:"port"`
	AllowPrivateAddress bool   `json:"allowPrivateAddress"`
	Status              string `json:"status"`
	LastError           string `json:"lastError"`
}

func (p *panel) node(name string) (nodeRow, bool) {
	p.t.Helper()
	var rows []nodeRow
	if err := json.Unmarshal(p.call(http.MethodGet, "/panel/api/nodes/list", nil), &rows); err != nil {
		p.t.Fatalf("%s nodes: %v", p.name, err)
	}
	for _, r := range rows {
		if r.Name == name {
			return r, true
		}
	}
	return nodeRow{}, false
}

// installBackpack puts the BackPack binary named by XUI_NODE_E2E_BACKPACK into the panel's bin folder.
func (p *panel) installBackpack(src string) {
	p.t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.dir, "bin", "backpack"), data, 0o755); err != nil {
		p.t.Fatal(err)
	}
}

// The master never dials the node: the only address it holds for it is its own loopback.
func TestANodeEnrolsByDiallingInAndIsManagedThroughItsTunnel(t *testing.T) {
	backpackBinary := os.Getenv("XUI_NODE_E2E_BACKPACK")
	if backpackBinary == "" {
		t.Skip("XUI_NODE_E2E_BACKPACK is not set; a node enrols over a BackPack tunnel")
	}
	if os.Getenv("XUI_NODE_E2E_XRAY_BINARY") == "" {
		t.Skip("XUI_NODE_E2E_XRAY_BINARY is not set; the tunnels start after the core")
	}
	bin := panelBinary(t)
	master := newPanel(t, bin, "enrol-master")
	node := newPanel(t, bin, "enrol-node")
	master.installBackpack(backpackBinary)
	node.installBackpack(backpackBinary)
	master.start()
	node.start()

	var invitation struct {
		Link string `json:"link"`
	}
	obj := master.call(http.MethodPost, "/panel/api/enrolments/add", map[string]any{
		"name": "abroad", "panelUrl": master.url() + "/", "address": "127.0.0.1", "port": freePort(t),
		"engine": "backpack", "transport": "tcpmux",
	})
	if err := json.Unmarshal(obj, &invitation); err != nil || !strings.HasPrefix(invitation.Link, "dalan://enrol/") {
		t.Fatalf("enrolments/add = %s (%v)", obj, err)
	}
	if _, ok := master.node("abroad"); ok {
		t.Fatalf("the node is listed before it enrolled")
	}

	node.cli("enrol", invitation.Link)
	// What "dalan enrol" does after the binary returns: restart Xray so it opens the tunnel.
	if err := node.cmd.Process.Signal(syscall.SIGUSR1); err != nil {
		t.Fatalf("signal node: %v", err)
	}

	row, ok := master.node("abroad")
	if !ok || row.Address != "127.0.0.1" || !row.AllowPrivateAddress || row.Port == node.port {
		t.Fatalf("master's node row = %+v (found %v), want a loopback address on a management port, not the node's own port %d", row, ok, node.port)
	}
	eventually(t, 120*time.Second, "master sees the node online through the tunnel", func() (bool, string) {
		r, _ := master.node("abroad")
		return r.Status == "online", fmt.Sprintf("status=%q lastError=%q", r.Status, r.LastError)
	})

	// Management really flows: an inbound created on the master for this node arrives on the node.
	port := freePort(t)
	master.call(http.MethodPost, "/panel/api/inbounds/add", vlessInbound("through-tunnel", port, &row.Id, vlessClient("tunnelled-user")))
	eventually(t, 90*time.Second, "the node receives an inbound pushed through the tunnel", func() (bool, string) {
		ib, found := node.inboundOnPort(port)
		return found && hasAll(ib.emails(), "tunnelled-user"), fmt.Sprintf("found=%v", found)
	})

	again := exec.Command(node.bin, "enrol", invitation.Link)
	again.Env = node.env()
	out, err := again.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "not valid") {
		t.Fatalf("a second enrol with the same link: err=%v output=%s; want a refusal", err, out)
	}
}
