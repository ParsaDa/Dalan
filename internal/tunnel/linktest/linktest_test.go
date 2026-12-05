package linktest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testLink = "ctunnel-test://eyJoIjoiMjAzLjAuMTEzLjEwIn0"

func fakeCLI(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ctunnel-cli")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

const responderScript = `
case "$1" in
conntest-server)
  echo "responder ready: UDP 7712, TCP 7711"
  echo "on the kharej server run:"
  echo "  sudo ctunnel conntest 'ctunnel-test://eyJoIjoiMjAzLjAuMTEzLjEwIn0'"
  echo "host=$2"
  exec sleep 30;;
conntest)
  echo "args: $*"
  echo "CONNECTION TEST"
  [ "$2" = "-only" ] && [ "$3" = "fail" ] && { echo "the Iran server did not answer"; exit 1; }
  exit 0;;
esac
`

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestStartResponderReturnsTheLinkTheCLIPrintsAndPassesTheHost(t *testing.T) {
	s := New(fakeCLI(t, responderScript))
	t.Cleanup(s.StopResponder)
	if err := s.StartResponder("203.0.113.10"); err != nil {
		t.Fatal(err)
	}
	st := s.State()
	if !st.Installed || !st.Responder.Active || st.Responder.Link != testLink || st.Responder.Host != "203.0.113.10" {
		t.Fatalf("state = %+v", st.Responder)
	}
	waitFor(t, "the host argument in the output", func() bool { return strings.Contains(s.State().Responder.Output, "host=203.0.113.10") })
	if err := s.StartResponder("203.0.113.10"); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("a second responder: err = %v, want one saying it is already running", err)
	}
	s.StopResponder()
	if st := s.State(); st.Responder.Active || st.Responder.Link != "" {
		t.Fatalf("after stop the responder is %+v, want none", st.Responder)
	}
	if err := s.StartResponder(""); err != nil {
		t.Fatalf("a responder can start again after a stop: %v", err)
	}
	waitFor(t, "an empty host argument", func() bool { return strings.Contains(s.State().Responder.Output, "host=\n") })
}

func TestStartResponderRefusesWhatCouldNotWork(t *testing.T) {
	cases := []struct {
		name, binary, host, want string
	}{
		{"not an address", fakeCLI(t, responderScript), "example.com", "IPv4"},
		{"an address of the wrong family", fakeCLI(t, responderScript), "2001:db8::1", "IPv4"},
		{"no CLI installed", filepath.Join(t.TempDir(), "missing"), "203.0.113.10", "not installed"},
		{"the CLI stops at once", fakeCLI(t, "echo 'listen udp :7712: address already in use'; exit 3"), "203.0.113.10", "address already in use"},
	}
	for _, c := range cases {
		s := New(c.binary)
		err := s.StartResponder(c.host)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one naming %q", c.name, err, c.want)
		}
		if s.State().Responder.Active {
			t.Errorf("%s: a responder is active after the refusal", c.name)
		}
	}
}

func TestTheResponderStopsOnItsOwnWhenItsTimeIsUp(t *testing.T) {
	s := New(fakeCLI(t, responderScript))
	s.ResponderTTL = 300 * time.Millisecond
	if err := s.StartResponder("203.0.113.10"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the responder to expire", func() bool { return !s.State().Responder.Active })
}

func TestRunTestPassesTheLinkAndTheMethodsAndKeepsTheOutput(t *testing.T) {
	s := New(fakeCLI(t, responderScript))
	if err := s.StartTest(testLink, []string{"tcp", "udp", "tcp"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the test to finish", func() bool { return s.State().Test.Status == StatusDone })
	st := s.State().Test
	if want := "args: conntest -only tcp,udp " + testLink; !strings.Contains(st.Output, want) {
		t.Fatalf("output = %q, want a line %q", st.Output, want)
	}
	if st.Error != "" || st.FinishedAt < st.StartedAt || st.StartedAt == 0 {
		t.Fatalf("test = %+v", st)
	}
	if got := strings.Join(st.Methods, ","); got != "tcp,udp" {
		t.Fatalf("methods = %q, want each once", got)
	}
}

func TestRunTestWithNoMethodsTestsEverything(t *testing.T) {
	s := New(fakeCLI(t, responderScript))
	if err := s.StartTest(testLink, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the test to finish", func() bool { return s.State().Test.Status == StatusDone })
	if out := s.State().Test.Output; !strings.Contains(out, "args: conntest "+testLink) || strings.Contains(out, "-only") {
		t.Fatalf("output = %q, want no -only", out)
	}
}

func TestAFailedTestSaysWhyInItsLastLine(t *testing.T) {
	s := New(fakeCLI(t, responderScript))
	if err := s.StartTest(testLink, []string{"fail"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the test to fail", func() bool { return s.State().Test.Status == StatusFailed })
	if got := s.State().Test.Error; got != "the Iran server did not answer" {
		t.Fatalf("error = %q", got)
	}
}

func TestRunTestRefusesALinkOrMethodItCannotPassOn(t *testing.T) {
	s := New(fakeCLI(t, responderScript))
	cases := []struct {
		name    string
		link    string
		methods []string
	}{
		{"a link of another kind", "https://example.com/x", nil},
		{"a link with a space", "ctunnel-test://abc def", nil},
		{"a link that is only the prefix", "ctunnel-test://", nil},
		{"a method that looks like a flag", testLink, []string{"-new"}},
		{"a method with a comma", testLink, []string{"tcp,udp"}},
		{"a method in capitals", testLink, []string{"TCP"}},
	}
	for _, c := range cases {
		if err := s.StartTest(c.link, c.methods); err == nil {
			t.Errorf("%s was accepted", c.name)
		}
		if s.State().Test.Status != StatusIdle {
			t.Errorf("%s: a test started anyway (%s)", c.name, s.State().Test.Status)
		}
	}
}

func TestOnlyOneTestRunsAtATimeAndItCanBeStopped(t *testing.T) {
	s := New(fakeCLI(t, "sleep 30\n"))
	if err := s.StartTest(testLink, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.StartTest(testLink, nil); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("a second test: err = %v, want one saying it is already running", err)
	}
	s.StopTest()
	waitFor(t, "the test to stop", func() bool { return s.State().Test.Status == StatusStopped })
}

func TestTheOutputKeepsItsTailAndLosesTerminalCodes(t *testing.T) {
	s := New(fakeCLI(t, `i=0; while [ $i -lt 4000 ]; do echo "line $i padding padding padding padding"; i=$((i+1)); done; printf '\033[31mred\033[0m\n'; echo THE-END`))
	if err := s.StartTest(testLink, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the test to finish", func() bool { return s.State().Test.Status == StatusDone })
	out := s.State().Test.Output
	if len(out) > maxOutput {
		t.Fatalf("output is %d bytes, want at most %d", len(out), maxOutput)
	}
	if !strings.HasSuffix(strings.TrimSpace(out), "red\nTHE-END") || strings.Contains(out, "\033") {
		t.Fatalf("output tail = %q", out[max(0, len(out)-60):])
	}
}

func TestTheTestShowsWhatACLIPrintsOnlyToATerminalWhileItIsStillRunning(t *testing.T) {
	s := New(fakeCLI(t, `if [ -t 1 ]; then echo "rev+tcp 12 ms"; fi; sleep 30`))
	if err := s.StartTest(testLink, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.StopTest)
	waitFor(t, "the first row while the test runs", func() bool {
		st := s.State().Test
		return st.Status == StatusRunning && strings.Contains(st.Output, "rev+tcp 12 ms")
	})
}

func TestTheStopEndsTheCLIRunningUnderTheTerminalToo(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "alive")
	s := New(fakeCLI(t, `while true; do date +%s%N > '`+marker+`'; sleep 0.1; done`))
	if err := s.StartTest(testLink, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the CLI to run", func() bool { _, err := os.Stat(marker); return err == nil })
	s.StopTest()
	waitFor(t, "the test to stop", func() bool { return s.State().Test.Status == StatusStopped })
	before, _ := os.ReadFile(marker)
	time.Sleep(400 * time.Millisecond)
	after, _ := os.ReadFile(marker)
	if string(before) != string(after) {
		t.Fatal("the CLI kept running after the stop")
	}
}

func TestTerminalLineEndingsAndRewrittenLinesReadAsPlainLines(t *testing.T) {
	var out tail
	if _, err := out.Write([]byte("a\r\nprogress 10%\rprogress 90%\r\nlast")); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "a\nprogress 90%\nlast"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestTheLiveTableRewritesItsRowsInPlaceLikeATerminal(t *testing.T) {
	var out tail
	write := func(s string) {
		if _, err := out.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	write("CONNECTION TEST\nMODE METHOD\n🟡 DIRECT game-udp TESTING 0/15\n🟡 DIRECT tcp TESTING 0/15\n")
	write("\x1b[2F\x1b[2K🟢 DIRECT game-udp OK 15/15\x1b[2E")
	write("\x1b[1F\x1b[2K🟢 DIRECT tcp OK 15/15\x1b[1E")
	want := "CONNECTION TEST\nMODE METHOD\n🟢 DIRECT game-udp OK 15/15\n🟢 DIRECT tcp OK 15/15\n"
	if got := out.String(); got != want {
		t.Fatalf("live table = %q\nwant %q: each redraw used to be appended, so rows repeated", got, want)
	}
	write("\x1b[4F\x1b[JVERDICT\nbest: game-udp\n")
	if got, want := out.String(), "VERDICT\nbest: game-udp\n"; got != want {
		t.Fatalf("after the table is cleared = %q, want only the verdict %q", got, want)
	}
}
