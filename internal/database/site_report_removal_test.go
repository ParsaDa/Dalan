package database

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// A 0.8.1 server holds which sites its clients opened; the upgrade must leave none of it, in the
// database, in the file next to it, or in the activity log that names the recorded clients.
func TestUpgradeDeletesTheSiteReport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x-ui.db")
	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = CloseDB() })
	conn := GetDB()
	for _, statement := range []string{
		`CREATE TABLE site_log_clients (email text, owner text, since integer, seen_at integer, PRIMARY KEY (email, owner))`,
		`INSERT INTO site_log_clients VALUES ('ali', '', 1, 1)`,
		`INSERT INTO activities (at, actor, action, target, node_id) VALUES (1, 'you', 'sites.record.enable', 'ali', 0), (2, 'you', 'client.add', 'ali', 0)`,
	} {
		if err := conn.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	files := []string{"sites.db", "sites.db-wal", "sites.db-shm"}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("ali example.com"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := InitDB(path); err != nil {
		t.Fatal(err)
	}
	if GetDB().Migrator().HasTable("site_log_clients") {
		t.Error("the list of recorded clients survived the upgrade")
	}
	for _, name := range files {
		if _, err := os.Stat(filepath.Join(dir, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s survived the upgrade (%v)", name, err)
		}
	}
	var actions []string
	if err := GetDB().Model(&model.Activity{}).Order("id").Pluck("action", &actions).Error; err != nil {
		t.Fatal(err)
	}
	if len(actions) != 1 || actions[0] != "client.add" {
		t.Errorf("activity log = %v, want only client.add", actions)
	}
}
