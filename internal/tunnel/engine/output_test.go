package engine

import (
	"slices"
	"testing"
)

func TestEngineOutputReachesTheLogWithoutTerminalColourCodes(t *testing.T) {
	var got []string
	s := &Supervisor{Name: "BackPack", LogLine: func(_, line string) { got = append(got, line) }}
	out := s.outputFor("de1")
	_, _ = out.Write([]byte("05-Dec 01:04:15 [\x1b[32mINFO\x1b[0m] transport wssmux is up\n"))
	if want := []string{"05-Dec 01:04:15 [INFO] transport wssmux is up"}; !slices.Equal(got, want) {
		t.Fatalf("logged %q, want %q: the Logs page shows the raw escape codes", got, want)
	}
}
