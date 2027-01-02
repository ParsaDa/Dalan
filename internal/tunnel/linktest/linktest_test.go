package linktest

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

const host = "127.0.0.1"

func TestMain(m *testing.M) {
	readyWait, speedPhase, speedWarm = 1500*time.Millisecond, 400*time.Millisecond, 100*time.Millisecond
	os.Exit(m.Run())
}

// idleEngine is a binary that only says one line and stays up. Both ends of these tests share one loopback, so
// what a real engine would carry between two servers is already there.
func idleEngine(t *testing.T, says string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engine")
	script := "#!/bin/sh\necho \"" + says + "\"\necho $$ >> \"$0.pids\"\nexec sleep 300\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func servers(t *testing.T, engines ...Engine) (entry, exit *Session) {
	t.Helper()
	entry, exit = New(engines...), New(engines...)
	t.Cleanup(entry.Close)
	t.Cleanup(exit.Close)
	return entry, exit
}

func invited(t *testing.T, entry *Session, engineID string) string {
	t.Helper()
	if err := entry.StartResponder(engineID, host, freePort(t)); err != nil {
		t.Fatalf("StartResponder: %v", err)
	}
	return entry.State().Responder.Link
}

func waitFor(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(within); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("%s did not happen within %s", what, within)
}

func finishedRun(t *testing.T, exit *Session) LinkTestRun {
	t.Helper()
	waitFor(t, "the end of the test", 40*time.Second, func() bool { return exit.State().Test.Status != StatusRunning })
	return exit.State().Test
}

func reverse(method string) LinkTestMethod { return LinkTestMethod{model.TunnelModeReverse, method} }
func direct(method string) LinkTestMethod  { return LinkTestMethod{model.TunnelModeDirect, method} }

func TestEachMethodIsMeasuredThroughItsTunnelAndBothServersShowIt(t *testing.T) {
	entry, exit := servers(t, Rakhsh(idleEngine(t, "up")))
	link := invited(t, entry, model.TunnelEngineRakhsh)
	if err := exit.StartTest(link, []LinkTestMethod{direct("shabdiz-udp"), reverse("tcp"), reverse("shabdiz-gre6")}, true); err != nil {
		t.Fatal(err)
	}
	run := finishedRun(t, exit)
	if run.Status != StatusDone || len(run.Rows) != 3 {
		t.Fatalf("test ended as %s (%s) with %d rows, want done with 3", run.Status, run.Error, len(run.Rows))
	}
	stream, ipv6, datagram := run.Rows[0], run.Rows[1], run.Rows[2]
	for _, row := range []LinkTestRow{stream, datagram} {
		if row.Status != RowOK || row.PingMs <= 0 || row.DownMbps <= 0 || row.UpMbps <= 0 || row.Bytes == 0 {
			t.Errorf("%s %s = %+v, want a ping and both speeds", row.Mode, row.Method, row)
		}
	}
	if stream.Method != "tcp" || stream.LossPct != -1 {
		t.Errorf("tcp row = %+v; a stream hides its loss, so it must not claim one", stream)
	}
	if datagram.Method != "shabdiz-udp" || datagram.Mode != model.TunnelModeDirect || datagram.LossPct < 0 || datagram.LossPct > 5 {
		t.Errorf("shabdiz-udp row = %+v, want a loss near 0 on loopback", datagram)
	}
	if ipv6.Status != RowSkipped || ipv6.Code != CodeNeedsIPv6 {
		t.Errorf("shabdiz-gre6 row = %+v, want it skipped on IPv4", ipv6)
	}
	seen := entry.State().Responder
	for i, row := range run.Rows {
		if seen.Rows[i] != row {
			t.Errorf("the entry shows %+v, the exit %+v", seen.Rows[i], row)
		}
	}
	if !seen.Active || seen.Link != link {
		t.Error("the link stopped working after one test; it should serve until it expires")
	}
}

func TestAMethodThatDoesNotConnectSaysSoAndTheNextOneStillRuns(t *testing.T) {
	entry, exit := servers(t, BackPack(idleEngine(t, "error: handshake refused")))
	link := invited(t, entry, model.TunnelEngineBackpack)
	// sni needs the network interface a real engine makes, so here nothing answers behind it.
	if err := exit.StartTest(link, []LinkTestMethod{direct("sni"), direct("pck")}, false); err != nil {
		t.Fatal(err)
	}
	run := finishedRun(t, exit)
	if run.Status != StatusDone {
		t.Fatalf("status = %s (%s), want done", run.Status, run.Error)
	}
	pck, sni := run.Rows[0], run.Rows[1]
	if sni.Status != StatusFailed || sni.Code != CodeNoAnswer || sni.Detail != "error: handshake refused" {
		t.Errorf("sni row = %+v, want noAnswer with what the engine said", sni)
	}
	if pck.Status != RowOK || pck.PingMs <= 0 || pck.DownMbps != 0 {
		t.Errorf("pck row = %+v, want its ping and, with speed off, no speed", pck)
	}
}

func TestAMethodMovesToAnotherRelayPortWhenTheExitAlreadyUsesTheFirst(t *testing.T) {
	entry, exit := servers(t, Rakhsh(idleEngine(t, "up")))
	taken, err := net.Listen("tcp", host+":63777")
	if err != nil {
		t.Skipf("the port this test takes is in use: %v", err)
	}
	defer taken.Close()
	// Both ends share this machine, so only the exit's own listen can find the port taken.
	ports := []int{63777, 63778, 63779, 63780, 63781}
	var drawn int
	entry.relayPort = func() (int, error) {
		drawn++
		return ports[drawn-1], nil
	}
	if err := exit.StartTest(invited(t, entry, model.TunnelEngineRakhsh), []LinkTestMethod{reverse("tcp")}, false); err != nil {
		t.Fatal(err)
	}
	if row := finishedRun(t, exit).Rows[0]; row.Status != RowOK || drawn != 2 {
		t.Errorf("row = %+v after %d ports, want it to work on the second", row, drawn)
	}
}

func TestARelayPortThatAnotherProgramHoldsHereIsNotOffered(t *testing.T) {
	tcp, err := net.Listen("tcp", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	udp, err := net.ListenPacket("udp", host+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	draws := []int{tcp.Addr().(*net.TCPAddr).Port, udp.LocalAddr().(*net.UDPAddr).Port, freePort(t)}
	next := 0
	got, err := freeRelayPort(func() (int, error) { next++; return draws[next-1], nil })
	if err != nil || got != draws[2] {
		t.Errorf("port = %d, %v; want %d, past the two that are held", got, err, draws[2])
	}
}

func TestStoppingATestKeepsItsResultsAndFreesTheEntryForTheNextOne(t *testing.T) {
	binary := idleEngine(t, "up")
	entry, exit := servers(t, Rakhsh(binary))
	link := invited(t, entry, model.TunnelEngineRakhsh)
	if err := exit.StartTest(link, []LinkTestMethod{reverse("tcp"), reverse("tls"), reverse("ws"), reverse("wss")}, true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the first result", 20*time.Second, func() bool { return exit.State().Test.Rows[0].Status == RowOK })
	exit.StopTest()
	run := finishedRun(t, exit)
	if run.Status != StatusStopped || run.Rows[0].Status != RowOK || run.Rows[3].Status != StatusStopped {
		t.Fatalf("after Stop: %s, rows %+v", run.Status, run.Rows)
	}
	waitFor(t, "the entry noticing", 10*time.Second, func() bool { return entry.State().Responder.Peer == "" })
	if err := exit.StartTest(link, []LinkTestMethod{reverse("tcp")}, false); err != nil {
		t.Fatal(err)
	}
	if run := finishedRun(t, exit); run.Status != StatusDone {
		t.Fatalf("a second test with the same link ended as %s: %s", run.Status, run.Error)
	}

	entry.Close()
	pids, err := os.ReadFile(binary + ".pids")
	if err != nil {
		t.Fatal(err)
	}
	for _, pid := range strings.Fields(string(pids)) {
		if _, err := os.Stat("/proc/" + pid); err == nil {
			t.Errorf("engine process %s still runs after the test", pid)
		}
	}
}

func TestATestThatCannotReachItsEntryServerSaysWhy(t *testing.T) {
	entry, exit := servers(t, Rakhsh(idleEngine(t, "up")))
	link := invited(t, entry, model.TunnelEngineRakhsh)
	i, err := parseLink(link)
	if err != nil {
		t.Fatal(err)
	}
	other, closed := i, i
	other.Token = "8d6f3a0e-5c1b-4f0e-9a51-2f6d1c7b9e10"
	closed.Port = freePort(t)
	for _, tc := range []struct {
		name, code string
		invite     invite
	}{{"a link of another test", CodeRefused, other}, {"a closed port", CodeUnreachable, closed}} {
		t.Run(tc.name, func(t *testing.T) {
			link, err := tc.invite.link()
			if err != nil {
				t.Fatal(err)
			}
			if err := exit.StartTest(link, []LinkTestMethod{reverse("tcp")}, false); err != nil {
				t.Fatal(err)
			}
			if run := finishedRun(t, exit); run.Status != StatusFailed || run.Code != tc.code {
				t.Errorf("ended as %s with code %q (%s), want failed with %q", run.Status, run.Code, run.Error, tc.code)
			}
		})
	}
}

func TestWhatCannotWorkIsRefusedBeforeAnythingRuns(t *testing.T) {
	entry, exit := servers(t, Rakhsh(idleEngine(t, "up")), CTunnel(filepath.Join(t.TempDir(), "missing")))
	for name, err := range map[string]error{
		"only plain IPv4":   entry.StartResponder(model.TunnelEngineRakhsh, "vpn.example.com", 0),
		"not installed":     entry.StartResponder(model.TunnelEngineCTunnel, host, 0),
		"unknown engine":    entry.StartResponder("wireguard", host, 0),
		"no ports after it": entry.StartResponder(model.TunnelEngineRakhsh, host, 65534),
		"not a test link":   exit.StartTest("dalan://tunnel/abc", nil, true),
		"an old test link":  exit.StartTest("ctunnel-test://eyJoIjoiMjAzLjAuMTEzLjEwIn0", nil, true),
		"half a test link":  exit.StartTest("dalan-test://eyJ2Ijox", nil, true),
		"no engine to test": exit.StartTest("dalan-test://", nil, true),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	link := invited(t, entry, model.TunnelEngineRakhsh)
	if err := exit.StartTest(link, []LinkTestMethod{reverse("game-udp")}, true); err == nil || !strings.Contains(err.Error(), "game-udp") {
		t.Errorf("a method of another engine gave %v, want an error naming it", err)
	}
	if err := entry.StartTest(link, nil, true); !errors.Is(err, errBothEnds) {
		t.Errorf("testing against itself gave %v, want errBothEnds", err)
	}
	if err := entry.StartResponder(model.TunnelEngineRakhsh, host, freePort(t)); err == nil {
		t.Error("a second link was handed out while the first one waits")
	}
}

func TestALinkStopsWorkingWhenItsTimeIsUp(t *testing.T) {
	entry, exit := servers(t, Rakhsh(idleEngine(t, "up")))
	entry.ttl = 200 * time.Millisecond
	link := invited(t, entry, model.TunnelEngineRakhsh)
	waitFor(t, "the link expiring", 3*time.Second, func() bool { return !entry.State().Responder.Active })
	if err := exit.StartTest(link, []LinkTestMethod{reverse("tcp")}, false); err != nil {
		t.Fatal(err)
	}
	if run := finishedRun(t, exit); run.Code != CodeUnreachable {
		t.Errorf("an expired link ended as %s %q, want unreachable", run.Status, run.Code)
	}
}

// lossy echoes datagrams but swallows one in four.
type lossy struct{ back chan []byte }

func (l lossy) send(b []byte) error {
	if binary.BigEndian.Uint32(b)%4 != 0 {
		l.back <- b
	}
	return nil
}

func (l lossy) receive(ctx context.Context) ([]byte, error) {
	select {
	case b := <-l.back:
		return b, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestLossIsTheShareOfProbesThatNeverCameBack(t *testing.T) {
	got, err := measureLoss(t.Context(), lossy{make(chan []byte, lossProbes)})
	if err != nil || got != 25 {
		t.Fatalf("loss = %v%% (%v), want 25%%", got, err)
	}
}

func TestEveryMethodOffersATunnelThatBothEndsAccept(t *testing.T) {
	probe := forwarder.CTunnelProbe
	forwarder.CTunnelProbe = func(bool) error { return nil }
	ping, raw := forwarder.DalanPingProbe, forwarder.DalanRawProbe
	allowed := func() error { return nil } // these need root, which a build server does not give
	forwarder.DalanPingProbe, forwarder.DalanRawProbe = allowed, allowed
	t.Cleanup(func() {
		forwarder.CTunnelProbe, forwarder.DalanPingProbe, forwarder.DalanRawProbe = probe, ping, raw
	})
	for _, e := range []Engine{Dalan(""), BackPack(""), Rakhsh(""), CTunnel("")} {
		for _, m := range e.Methods {
			if m.Method == needsIPv6 {
				continue
			}
			t.Run(e.ID+"/"+m.Mode+"/"+m.Method, func(t *testing.T) {
				entry, err := newTunnel(e.ID, m, "192.0.2.1", "192.0.2.2", 7712, 63500)
				if err != nil {
					t.Fatalf("entry end: %v", err)
				}
				link, err := tunnel.SetupLink(entry)
				if err != nil {
					t.Fatalf("link: %v", err)
				}
				exit, err := exitTunnel(link, e.ID, m)
				if err != nil {
					t.Fatalf("exit end: %v", err)
				}
				mine, _ := endpoints(entry)
				theirs, door := endpoints(exit)
				if door != "" && mine != door || door == "" && mine != theirs {
					t.Errorf("the entry asks at %s and the exit answers at %s %s", mine, theirs, door)
				}
			})
		}
	}
}
