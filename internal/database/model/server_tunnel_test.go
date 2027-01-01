package model

import (
	"regexp"
	"testing"
)

func TestTunnelFileNameIsSafeForAnyNameAndKeepsOldFilesInPlace(t *testing.T) {
	if got := (ServerTunnel{Name: "de1"}).FileName(); got != "de1" {
		t.Fatalf("FileName of an old name = %q, want it unchanged so that a stored tunnel keeps its files", got)
	}
	safe := regexp.MustCompile(`^_[0-9a-f]{12}$`)
	seen := map[string]string{}
	for _, name := range []string{"Germany 2", "germany 2", "آلمان یک", "DE1", "a-name-that-is-longer-than-thirty-one-characters"} {
		got := ServerTunnel{Name: name}.FileName()
		if !safe.MatchString(got) {
			t.Errorf("FileName(%q) = %q, want a short ASCII name with no space or separator", name, got)
		}
		if other, twice := seen[got]; twice {
			t.Errorf("%q and %q share the files of %q", name, other, got)
		}
		seen[got] = name
	}
}
