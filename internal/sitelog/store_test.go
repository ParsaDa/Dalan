package sitelog

import (
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "sites.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func visit(email, host, outcome string, at time.Time) Visit {
	return Visit{Email: email, Host: host, Path: "direct", Outcome: outcome, At: at}
}

func list(t *testing.T, s *Store, now time.Time, f Filter) []SiteVisit {
	t.Helper()
	f.PageSize = 100
	rows, total, err := s.List(now, f)
	if err != nil || int(total) != len(rows) {
		t.Fatalf("List = %d rows of %d (%v)", len(rows), total, err)
	}
	return rows
}

func TestStoreCountsAnHourInOneRowAndSplitsOutcomes(t *testing.T) {
	s := openStore(t)
	at := time.Date(2026, 12, 26, 10, 5, 0, 0, time.UTC)
	for _, batch := range [][]Visit{
		{visit("ali", "a.test", OutcomeOpened, at), visit("ali", "a.test", OutcomeOpened, at.Add(time.Minute))},
		{visit("ali", "a.test", OutcomeOpened, at.Add(30*time.Minute)), visit("ali", "a.test", OutcomeFailed, at)},
		{visit("ali", "a.test", OutcomeOpened, at.Add(time.Hour))},
	} {
		if err := s.Add(batch); err != nil {
			t.Fatal(err)
		}
	}
	rows := list(t, s, at.Add(time.Hour), Filter{Outcome: OutcomeOpened})
	if len(rows) != 2 || rows[1].Count != 3 || rows[1].FirstAt != at.Unix() || rows[1].LastAt != at.Add(30*time.Minute).Unix() {
		t.Fatalf("rows = %+v, want this hour with 3 opened between 10:05 and 10:35", rows)
	}
	if failed := list(t, s, at, Filter{Outcome: OutcomeFailed}); len(failed) != 1 || failed[0].Count != 1 {
		t.Fatalf("failed = %+v", failed)
	}
}

func TestStoreForgetsAfterSevenDays(t *testing.T) {
	s := openStore(t)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	old, recent := now.Add(-Keep-time.Minute), now.Add(-Keep+time.Minute)
	if err := s.Add([]Visit{visit("ali", "old.test", OutcomeOpened, old), visit("ali", "new.test", OutcomeOpened, recent)}); err != nil {
		t.Fatal(err)
	}
	if rows := list(t, s, now, Filter{}); len(rows) != 1 || rows[0].Host != "new.test" {
		t.Fatalf("shown before the cleanup: %+v", rows)
	}
	if err := s.Prune(now); err != nil {
		t.Fatal(err)
	}
	var left int64
	s.db.Model(&SiteVisit{}).Count(&left)
	if left != 1 {
		t.Fatalf("%d rows are still stored, want 1", left)
	}
}

func TestStoreCopiesOnlyWhatChangedOnANode(t *testing.T) {
	node, master := openStore(t), openStore(t)
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	pull := func() int {
		t.Helper()
		epoch, rev, err := master.Cursor(4)
		if err != nil {
			t.Fatal(err)
		}
		if epoch != node.Epoch {
			rev = 0
		}
		rows, err := node.Since(rev, []string{"ali"})
		if err != nil {
			t.Fatal(err)
		}
		if err := master.Copy(4, node.Epoch, rows); err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}
	add := func(v ...Visit) {
		t.Helper()
		if err := node.Add(v); err != nil {
			t.Fatal(err)
		}
	}
	add(visit("ali", "a.test", OutcomeOpened, at), visit("ali", "b.test", OutcomeOpened, at), visit("sara", "c.test", OutcomeOpened, at))
	if n := pull(); n != 2 {
		t.Fatalf("first pull copied %d rows, want ali's 2", n)
	}
	add(visit("ali", "a.test", OutcomeOpened, at.Add(time.Minute)))
	if n := pull(); n != 1 {
		t.Fatalf("second pull copied %d rows, want the changed one", n)
	}
	if n := pull(); n != 0 {
		t.Fatalf("third pull copied %d rows, want none", n)
	}
	rows := list(t, master, at.Add(time.Hour), Filter{Search: "a.test"})
	if len(rows) != 1 || rows[0].Count != 2 || rows[0].NodeId != 4 {
		t.Fatalf("copied row = %+v, want node 4 with a count of 2", rows)
	}

	// The node was reinstalled: its numbering starts over under another identity.
	node = openStore(t)
	add(visit("ali", "z.test", OutcomeOpened, at))
	if n := pull(); n != 1 {
		t.Fatalf("after a reinstall %d rows were copied, want 1", n)
	}
}

func TestStoreBoundsAClientThatOpensVeryManyPlaces(t *testing.T) {
	s := openStore(t)
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	visits := []Visit{}
	for i := range hostsPerHour + 40 {
		visits = append(visits, visit("ali", "h"+strconv.Itoa(i)+".test", OutcomeOpened, at))
	}
	if err := s.Add(visits); err != nil {
		t.Fatal(err)
	}
	totals, err := s.Totals(at, Filter{Email: "ali"})
	if err != nil {
		t.Fatal(err)
	}
	rest := int64(0)
	for _, total := range totals {
		if total.Host == manyHosts {
			rest = total.Count
		}
	}
	if len(totals) != hostsPerHour+1 || rest != 40 {
		t.Fatalf("%d hosts with %d in the shared row, want %d and 40", len(totals), rest, hostsPerHour+1)
	}
}

func TestStoreRenameAndForget(t *testing.T) {
	s := openStore(t)
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	if err := s.Add([]Visit{visit("ali", "a.test", OutcomeOpened, at), visit("sara", "b.test", OutcomeOpened, at), visit("reza", "c.test", OutcomeOpened, at)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename("ali", "ali2"); err != nil {
		t.Fatal(err)
	}
	if rows := list(t, s, at, Filter{Email: "ali2"}); len(rows) != 1 || rows[0].Host != "a.test" {
		t.Fatalf("renamed rows = %+v", rows)
	}
	if err := s.KeepOnly([]string{"ali2", "sara"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget([]string{"sara"}); err != nil {
		t.Fatal(err)
	}
	if rows := list(t, s, at, Filter{}); len(rows) != 1 || rows[0].Email != "ali2" {
		t.Fatalf("left = %+v, want only ali2", rows)
	}
}

func TestStoreNumbersKeepGrowingAfterADeleteAndARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sites.db")
	at := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Add([]Visit{visit("ali", "a.test", OutcomeOpened, at)}); err != nil {
		t.Fatal(err)
	}
	rows, _ := s.Since(0, []string{"ali"})
	seen := rows[0].Rev
	if err := s.Forget([]string{"ali"}); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Add([]Visit{visit("ali", "b.test", OutcomeOpened, at)}); err != nil {
		t.Fatal(err)
	}
	if rows, _ = s.Since(seen, []string{"ali"}); len(rows) != 1 {
		t.Fatalf("a panel that read up to %d gets %d rows, want the new one", seen, len(rows))
	}
}
