package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestUpdateBacksUpTheDatabaseAndKeepsThreeCopies(t *testing.T) {
	bash := requireBash(t)
	run := func(t *testing.T, dbType string) (string, []string) {
		dir := t.TempDir()
		write := func(name, content string) {
			t.Helper()
			path := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		write("x-ui.db", "live")
		write("x-ui.db-wal", "pending")
		for _, day := range []string{"01", "02", "03"} {
			write("before-update/x-ui-202001"+day+"-000000.db", "old")
		}
		write("before-update/x-ui-20200101-000000.db-wal", "old")
		write("before-update/mine.db", "the operator's own copy")
		write("env", "XUI_DB_FOLDER="+dir+"\nXUI_DB_TYPE="+dbType+"\n")
		out, err := exec.Command(bash, "-c", scriptFunction(t, "update.sh", "_backup_database")+"\n_backup_database \"$1\"", "bash", filepath.Join(dir, "env")).CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		entries, err := os.ReadDir(filepath.Join(dir, "before-update"))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return filepath.Join(dir, "before-update"), names
	}

	dir, names := run(t, "")
	if len(names) != 5 || !slices.Equal(names[:3], []string{"mine.db", "x-ui-20200102-000000.db", "x-ui-20200103-000000.db"}) {
		t.Fatalf("kept %v, want the operator's copy, the two newest old ones and the new pair", names)
	}
	for name, want := range map[string]string{names[3]: "live", names[4]: "pending"} {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want %q", name, got, err, want)
		}
	}
	if names[4] != names[3]+"-wal" {
		t.Errorf("the pending changes are in %s, not next to %s", names[4], names[3])
	}

	if _, names := run(t, "postgres"); len(names) != 5 || names[4] != "x-ui-20200103-000000.db" {
		t.Errorf("a panel on PostgreSQL left %v", names)
	}
}
