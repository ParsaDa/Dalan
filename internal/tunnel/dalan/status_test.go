package dalan

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func waitStatus(t *testing.T, path string, right func(*DalanStatus) bool) *DalanStatus {
	t.Helper()
	var st *DalanStatus
	for range 160 {
		if st, _ = ReadStatus(path); st != nil && right(st) {
			return st
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the status stayed %+v", st)
	return nil
}

func TestStatusNamesTheWayOfEachDirection(t *testing.T) {
	e := newEnds(t, 2)
	e.withUDP(t)
	e.entry.Status, e.exit.Status = filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	start(t, e.entry)
	alone := waitStatus(t, e.entry.Status, func(*DalanStatus) bool { return true })
	want := []DalanWay{{Way: pathHTTPS, State: WayClosed}, {Way: pathUDP, State: WayClosed}}
	if alone.Sending != "" || !slices.Equal(alone.Ways, want) {
		t.Fatalf("before the other end came: %+v", alone)
	}
	stopExit := start(t, e.exit)
	for _, path := range []string{e.entry.Status, e.exit.Status} {
		st := waitStatus(t, path, func(s *DalanStatus) bool { return s.Sending == pathHTTPS && s.Receiving == pathHTTPS })
		if st.Switch != nil {
			t.Fatalf("a change to %s before anything failed", st.Switch.To)
		}
	}
	c := dialUser(t, e.user)
	e.gate.down.Store(true)
	echoes(t, c, noise(4<<20), nil)

	// The gate drops what the entry sends, so that direction has to move; the other one may stay.
	st := waitStatus(t, e.entry.Status, func(s *DalanStatus) bool { return s.Sending == pathUDP })
	if st.Switch == nil || st.Switch.From != pathHTTPS || st.Switch.To != pathUDP {
		t.Fatalf("last switch at the entry %+v", st.Switch)
	}
	other := waitStatus(t, e.exit.Status, func(s *DalanStatus) bool { return s.Receiving == pathUDP })
	waitStatus(t, e.entry.Status, func(s *DalanStatus) bool { return s.Receiving == other.Sending })
	stopExit()
	if _, err := ReadStatus(e.exit.Status); err == nil {
		t.Fatal("a tunnel that stopped still has a status")
	}
}

// Pings travel over different connections, so an old one may come in last. It must not look like a change of way.
func TestALatePingChangesNoWay(t *testing.T) {
	p := newPair(t, echo, nil)
	from, over := p.entry, newPath(1, rankHTTPS)
	ping := func(level int) []byte {
		from.level = level
		return from.pingRecord(over, pingSize)[recHead:]
	}
	first, late, last := ping(rankHTTPS), ping(rankUDP), ping(rankHTTPS)
	for _, b := range [][]byte{first, last, late} {
		if _, ok := p.exit.handle(newPath(2, rankUDP), recPing, b); !ok {
			t.Fatal("a ping was refused")
		}
	}
	if st := p.exit.Ways(func(string) bool { return true }); st.Receiving != pathHTTPS || st.Switch != nil {
		t.Fatalf("receiving %s, switch %+v, want %s and none", st.Receiving, st.Switch, pathHTTPS)
	}
}
