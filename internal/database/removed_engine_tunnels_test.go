package database

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

func TestMigratingRemovesTunnelsOfEnginesThatNoLongerExistAndKeepsBackPackRakhshAndCarriers(t *testing.T) {
	dbDir := t.TempDir()
	dbPath := filepath.Join(dbDir, "x-ui.db")
	t.Setenv("XUI_DB_FOLDER", dbDir)
	t.Setenv("XUI_DB_TYPE", "sqlite")
	if err := InitDB(dbPath); err != nil {
		t.Fatal(err)
	}

	seed := GetDB()
	statements := []string{
		"INSERT INTO server_tunnels (id, name, engine, parent_id) VALUES (1, 'bp1', 'backpack', 0)",
		"INSERT INTO server_tunnels (id, name, engine, parent_id) VALUES (2, 'rk1', 'rakhsh', 0)",
		"INSERT INTO server_tunnels (id, name, engine, parent_id) VALUES (3, 'node-gone', 'gost', 0)",
		"INSERT INTO server_tunnels (id, name, engine, parent_id) VALUES (4, 'dalan-bench-1', 'backpack', 0)",
		`INSERT INTO tunnel_pools (id, name, members, route_inbounds, active) VALUES (1, 'main', '["bp1","kz1","rk1"]', '[]', 'kz1')`,
		"INSERT INTO node_enrolments (id, name, expires_at, used_at, tunnel_id, node_id, data_tunnel_id) VALUES (1, 'gone-node', 0, 5, 3, 7, 3)",
		"INSERT INTO node_enrolments (id, name, expires_at, used_at, tunnel_id, node_id, data_tunnel_id) VALUES (2, 'kept-node', 0, 5, 1, 8, 1)",
	}
	statements = append(statements, "INSERT INTO server_tunnels (name, engine, parent_id) VALUES ('carrier-t', 'carrier', 0)")
	for _, engine := range []string{"rathole", "backhaul", "kariz", "singbox", "xraycore"} {
		statements = append(statements,
			"INSERT INTO server_tunnels (name, engine, parent_id) VALUES ('"+engine+"-t', '"+engine+"', 0)")
	}
	statements = append(statements, "INSERT INTO server_tunnels (name, engine, parent_id) VALUES ('kz1', 'kariz', 0)")
	for _, statement := range statements {
		if err := seed.Exec(statement).Error; err != nil {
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
	var names []string
	if err := GetDB().Model(&model.ServerTunnel{}).Order("id").Pluck("name", &names).Error; err != nil {
		t.Fatal(err)
	}
	if want := []string{"bp1", "rk1", "dalan-bench-1", "carrier-t"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("surviving tunnels = %v, want %v", names, want)
	}
	var pool model.TunnelPool
	if err := GetDB().First(&pool).Error; err != nil {
		t.Fatal(err)
	}
	if want := []string{"bp1", "rk1"}; !reflect.DeepEqual(pool.Members, want) || pool.Active != "" {
		t.Fatalf("pool = members %v active %q, want members %v and no active member", pool.Members, pool.Active, want)
	}
	var enrolments []model.NodeEnrolment
	if err := GetDB().Order("id").Find(&enrolments).Error; err != nil {
		t.Fatal(err)
	}
	flagged := map[string]bool{}
	for _, e := range enrolments {
		flagged[e.Name] = e.NeedsReenrol
	}
	if want := map[string]bool{"gone-node": true, "kept-node": false}; !reflect.DeepEqual(flagged, want) {
		t.Fatalf("needs re-enrol = %v, want %v", flagged, want)
	}
}
