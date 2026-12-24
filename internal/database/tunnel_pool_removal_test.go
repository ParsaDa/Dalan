package database

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestRemovingTunnelPoolsMovesTheirInboundsToTheTunnelThatCarriedThem(t *testing.T) {
	dbDir := t.TempDir()
	dbPath := filepath.Join(dbDir, "x-ui.db")
	t.Setenv("XUI_DB_FOLDER", dbDir)
	t.Setenv("XUI_DB_TYPE", "sqlite")
	if err := InitDB(dbPath); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"CREATE TABLE tunnel_pools (id integer PRIMARY KEY, name text, members text, route_inbounds text, active text)",
		`INSERT INTO server_tunnels (id, name, engine, parent_id, route_inbounds) VALUES (1, 'a', 'backpack', 0, '["in-1"]')`,
		`INSERT INTO server_tunnels (id, name, engine, parent_id, route_inbounds) VALUES (2, 'b', 'rakhsh', 0, '["in-2"]')`,
		`INSERT INTO tunnel_pools VALUES (1, 'main', '["a","b"]', '["in-2","in-3"]', 'b')`,
		`INSERT INTO tunnel_pools VALUES (2, 'spare', '["gone","a"]', '["in-4"]', 'gone')`,
	} {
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
	got := map[string][]string{}
	for _, tn := range tunnels {
		got[tn.Name] = tn.RouteInbounds
	}
	want := map[string][]string{"a": {"in-1", "in-4"}, "b": {"in-2", "in-3"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("routed inbounds = %v, want %v", got, want)
	}
	if GetDB().Migrator().HasTable("tunnel_pools") {
		t.Fatal("the tunnel_pools table is still there")
	}
}
