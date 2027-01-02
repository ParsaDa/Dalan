package dalan

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// named answers every connection with its name, which tells one exit server from another.
func named(t *testing.T, name string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, name)
			_ = c.Close()
		}
	}()
	return l.Addr().String()
}

func answerAt(addr string) string {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return ""
	}
	defer c.Close()
	// A user who came as the tunnel broke is held until it returns, so the next try must still fit in the wait.
	_ = c.SetDeadline(time.Now().Add(downAfter + 2*time.Second))
	b, _ := io.ReadAll(c)
	return string(b)
}

func wantAnswer(t *testing.T, addr, want string, within time.Duration) {
	t.Helper()
	got, end := "", time.Now().Add(within)
	for time.Now().Before(end) {
		if got = answerAt(addr); got == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the user at %s reached %q, want %q", addr, got, want)
}

// nodes makes n reverse tunnels that listen on one port, each to an exit that answers with its number.
func nodes(t *testing.T, n int) []*ends {
	t.Helper()
	out := make([]*ends, n)
	for i := range out {
		e := newEnds(t, 2)
		e.entry.Secret = testSecret + string(rune('1'+i))
		e.exit.Secret = e.entry.Secret
		e.exit.Forwards[2].Target = named(t, string(rune('1'+i)))
		if i > 0 {
			e.entry.Listen = out[0].entry.Listen
			e.gate = newGate(t, e.entry.Listen)
			e.exit.Dial = e.gate.addr
		}
		out[i] = e
	}
	return out
}

func startHub(t *testing.T, configs map[string]Config) *Hub {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	h := NewHub(ctx)
	if err := h.Apply(configs); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); h.Wait() })
	return h
}

func TestTunnelsShareOnePort(t *testing.T) {
	for _, way := range []string{pathHTTPS, pathUDP, pathRaw, pathPing} {
		t.Run(way, func(t *testing.T) {
			e := nodes(t, 3)
			first := freeRange(t, 32)
			configs := map[string]Config{}
			for i, one := range e {
				for _, c := range []*Config{&one.entry, &one.exit} {
					c.Paths = []string{way}
					switch way {
					case pathUDP:
						c.UDPPorts = strconv.Itoa(first) + "-" + strconv.Itoa(first+31)
					case pathRaw:
						needRaw(t)
						c.RawPorts = strconv.Itoa(first) + "-" + strconv.Itoa(first+15)
						c.RawFlags = []string{"PA", "A", "mixed"}[i]
					case pathPing:
						needPing(t)
						c.PingMbit = 100
					}
				}
				configs[strconv.Itoa(i)] = one.entry
			}
			startHub(t, configs)
			for _, one := range e {
				start(t, one.exit)
			}
			for i, one := range e {
				wantAnswer(t, one.refused, strconv.Itoa(i+1), 10*time.Second)
				echoes(t, dialUser(t, one.user), noise(4<<20), nil)
			}
		})
	}
}

func TestChangingOneTunnelLeavesTheOthersConnected(t *testing.T) {
	e := nodes(t, 2)
	h := startHub(t, map[string]Config{"one": e[0].entry})
	start(t, e[0].exit)
	start(t, e[1].exit)
	c := dialUser(t, e[0].user)
	echoes(t, c, noise(1<<20), nil)

	apply := func(configs map[string]Config) {
		t.Helper()
		if err := h.Apply(configs); err != nil {
			t.Fatal(err)
		}
	}
	apply(map[string]Config{"one": e[0].entry, "two": e[1].entry})
	wantAnswer(t, e[1].refused, "2", 10*time.Second)
	moved := e[1].entry
	moved.Forwards = append([]Forward(nil), moved.Forwards...)
	moved.Forwards[2].Listen = freePort(t, "tcp")
	apply(map[string]Config{"one": e[0].entry, "two": moved})
	wantAnswer(t, moved.Forwards[2].Listen, "2", 10*time.Second)
	if got := answerAt(e[1].refused); got != "" {
		t.Fatalf("the old port still answers %q", got)
	}
	apply(map[string]Config{"one": e[0].entry})
	if got := answerAt(moved.Forwards[2].Listen); got != "" {
		t.Fatalf("a removed tunnel still answers %q", got)
	}
	echoes(t, c, noise(1<<20), nil)
}

func TestATunnelWhosePortIsTakenSaysSoAndStartsOnceItIsFree(t *testing.T) {
	e := nodes(t, 1)[0]
	busy, err := net.Listen("tcp", e.entry.Listen)
	if err != nil {
		t.Fatal(err)
	}
	e.entry.Status = filepath.Join(t.TempDir(), "s")
	startHub(t, map[string]Config{"one": e.entry})
	start(t, e.exit)
	st := waitStatus(t, e.entry.Status, func(s *DalanStatus) bool { return s.Problem != "" })
	if !strings.Contains(st.Problem, "address already in use") {
		t.Fatalf("problem = %q, want the reason the port cannot be opened", st.Problem)
	}
	_ = busy.Close()
	wantAnswer(t, e.refused, "1", 15*time.Second)
	waitStatus(t, e.entry.Status, func(s *DalanStatus) bool { return s.Problem == "" && s.Sending == pathHTTPS })
}

func TestServeFollowsItsFile(t *testing.T) {
	e := nodes(t, 2)
	path := filepath.Join(t.TempDir(), "all.json")
	write := func(configs map[string]Config) {
		b, err := json.Marshal(File{Tunnels: configs})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(map[string]Config{"one": e[0].entry})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, path) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve ended with %v", err)
		}
	})
	start(t, e[0].exit)
	start(t, e[1].exit)
	wantAnswer(t, e[0].refused, "1", 10*time.Second)
	write(map[string]Config{"one": e[0].entry, "two": e[1].entry})
	wantAnswer(t, e[1].refused, "2", 10*time.Second)
}

func TestTheBackupPortCarriesTheUsersWhileTheFirstIsBlocked(t *testing.T) {
	e := newEnds(t, 3)
	e.entry.BackupListen = freePort(t, "tcp")
	second := newGate(t, e.entry.BackupListen)
	e.exit.BackupDial = second.addr
	e.withUDP(t)
	e.exit.Status = filepath.Join(t.TempDir(), "s")
	start(t, e.entry)
	start(t, e.exit)
	c := dialUser(t, e.user)
	echoes(t, c, noise(1<<20), nil)
	on := func(way string) func(*DalanStatus) bool {
		return func(s *DalanStatus) bool { return s.Sending == way && s.Receiving == way }
	}
	waitStatus(t, e.exit.Status, on(pathHTTPS))
	e.gate.up.Store(true)
	e.gate.down.Store(true)
	echoes(t, c, noise(8<<20), nil)
	st := waitStatus(t, e.exit.Status, on(pathBackup))
	if st.Switch == nil || st.Switch.To != pathBackup {
		t.Fatalf("last change %+v, want one to the backup port", st.Switch)
	}
	e.gate.up.Store(false)
	e.gate.down.Store(false)
	waitStatus(t, e.exit.Status, on(pathHTTPS))
	echoes(t, c, noise(1<<20), nil)
}

func TestUsersOfATunnelThatIsDownGoThroughItsFirstBackupThatIsUp(t *testing.T) {
	e := nodes(t, 3)
	// The backups deliver the same service: the forward of the third port has one target everywhere.
	for _, one := range e {
		one.entry.Forwards[2].Target = "the service"
	}
	e[0].entry.Backups = []string{"1", "2"}
	startHub(t, map[string]Config{"0": e[0].entry, "1": e[1].entry, "2": e[2].entry})
	stop := start(t, e[0].exit)
	start(t, e[2].exit) // the first backup is down as well
	wantAnswer(t, e[0].refused, "1", 10*time.Second)
	wantAnswer(t, e[2].refused, "3", 10*time.Second)
	stop()
	wantAnswer(t, e[0].refused, "3", 15*time.Second)
	start(t, e[0].exit)
	wantAnswer(t, e[0].refused, "1", 15*time.Second)
}
