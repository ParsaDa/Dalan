package portcheck

import (
	"errors"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
)

func portOf(t *testing.T, addr net.Addr) int {
	t.Helper()
	_, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(port)
	return n
}

func TestExplainNamesWhoHoldsABusyPort(t *testing.T) {
	if _, err := os.Stat("/proc/net/tcp"); err != nil {
		t.Skip("needs /proc")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // held for the whole test
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := portOf(t, ln.Addr())
	_, busy := net.Listen("tcp", ln.Addr().String()) //nolint:noctx // expected to fail at once
	if busy == nil {
		t.Fatal("the port could be taken twice")
	}

	var held *InUse
	if !errors.As(Explain(busy, NetworkTCP, port), &held) || held.Pid != os.Getpid() || held.Process == "" {
		t.Fatalf("Explain = %+v, want this test's process %d", held, os.Getpid())
	}
	if Held(NetworkUDP, port) != nil {
		t.Error("the UDP port of the same number is reported busy")
	}

	NameOf = func(p int) string { return map[int]string{port: `the inbound "main"`}[p] }
	defer func() { NameOf = nil }()
	want := "TCP port " + strconv.Itoa(port) + ` is busy: the inbound "main" is using it (` + held.Process
	if got := Explain(busy, NetworkTCP, port).Error(); !strings.HasPrefix(got, want) {
		t.Errorf("message = %q, want it to start with %q", got, want)
	}

	other := errors.New("permission denied")
	if got := Explain(other, NetworkTCP, port); !errors.Is(got, other) || got.Error() != other.Error() {
		t.Errorf("Explain changed an error of another kind to %v", got)
	}
}

func TestHeldSeesAUDPPort(t *testing.T) {
	if _, err := os.Stat("/proc/net/udp"); err != nil {
		t.Skip("needs /proc")
	}
	pc, err := net.ListenPacket("udp", "127.0.0.1:0") //nolint:noctx // held for the whole test
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	port := portOf(t, pc.LocalAddr())
	if held := Held(NetworkUDP, port); held == nil || held.Pid != os.Getpid() {
		t.Fatalf("Held = %+v, want this test's process", held)
	}
}
