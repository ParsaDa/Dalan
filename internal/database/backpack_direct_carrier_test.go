package database

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestMigratingMovesDirectBackPackTunnelsOffTheCarriersBackPackTwoRemoved(t *testing.T) {
	dbDir := t.TempDir()
	dbPath := filepath.Join(dbDir, "x-ui.db")
	t.Setenv("XUI_DB_FOLDER", dbDir)
	t.Setenv("XUI_DB_TYPE", "sqlite")
	if err := InitDB(dbPath); err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`INSERT INTO server_tunnels (id, name, engine, mode, options) VALUES (1, 'udp1', 'backpack', 'direct', '{"carrier":"udp","paths":4,"mtu":1300}')`,
		`INSERT INTO server_tunnels (id, name, engine, mode, options) VALUES (2, 'quic1', 'backpack', 'direct', '{"carrier":"quic"}')`,
		`INSERT INTO server_tunnels (id, name, engine, mode, options) VALUES (3, 'none1', 'backpack', 'direct', '{}')`,
		`INSERT INTO server_tunnels (id, name, engine, mode, options) VALUES (4, 'xdi1', 'backpack', 'direct', '{"carrier":"xdi"}')`,
		`INSERT INTO server_tunnels (id, name, engine, mode, transport, options) VALUES (5, 'rev1', 'backpack', 'reverse', 'udp', '{}')`,
		`INSERT INTO server_tunnels (id, name, engine, mode, transport, options) VALUES (6, 'rk1', 'rakhsh', 'direct', 'quic', '{"carrier":"quic"}')`,
	}
	for _, statement := range statements {
		if err := GetDB().Exec(statement).Error; err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := CloseDB(); err != nil {
		t.Fatal(err)
	}

	if err := InitDB(dbPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = CloseDB() })
	var tunnels []model.ServerTunnel
	if err := GetDB().Order("id").Find(&tunnels).Error; err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]any{}
	for _, tu := range tunnels {
		got[tu.Name] = tu.Options
	}
	want := map[string]map[string]any{
		"udp1":  {"carrier": "pck", "mtu": float64(1300)},
		"quic1": {"carrier": "pck"},
		"none1": {"carrier": "pck"},
		"xdi1":  {"carrier": "xdi"},
		"rev1":  {},
		"rk1":   {"carrier": "quic"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("options after migrating = %v\nwant %v (BackPack v2 refuses udp, quic and no carrier at all)", got, want)
	}
}
