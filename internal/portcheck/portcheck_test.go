package portcheck

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
)

type fakeProcess struct {
	comm   string
	inodes []string
}

const tcpHeader = "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"

// fakeProc lays out the parts of /proc that Listeners reads: the two socket tables, and per process an
// fd directory with socket links plus its comm name.
func fakeProc(t *testing.T, tcp, tcp6 string, procs map[int]fakeProcess) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("net/tcp", tcpHeader+tcp)
	write("net/tcp6", tcpHeader+tcp6)
	for pid, p := range procs {
		pdir := filepath.Join(root, strconv.Itoa(pid))
		write(filepath.Join(strconv.Itoa(pid), "comm"), p.comm+"\n")
		if err := os.MkdirAll(filepath.Join(pdir, "fd"), 0o755); err != nil {
			t.Fatal(err)
		}
		for i, inode := range p.inodes {
			if err := os.Symlink("socket:["+inode+"]", filepath.Join(pdir, "fd", strconv.Itoa(i+3))); err != nil {
				t.Fatal(err)
			}
		}
	}
	return root
}

func TestListenersReadsOnlyListeningSocketsAndNamesTheProgramHoldingEach(t *testing.T) {
	tcp := "   0: 00000000:01BB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 111 1 0000000000000000 100 0 0 10 0\n" +
		"   1: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 222 1 0000000000000000 100 0 0 10 0\n" +
		"   2: 0F0A0A0A:01BB 0100A8C0:C350 01 00000000:00000000 00:00000000 00000000     0        0 333 1 0000000000000000 100 0 0 10 0\n"
	tcp6 := "   0: 00000000000000000000000000000000:0050 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 444 1 0000000000000000 100 0 0 10 0\n"
	root := fakeProc(t, tcp, tcp6, map[int]fakeProcess{
		100: {"xray", []string{"111"}},
		200: {"nginx", []string{"222"}},
	})

	got, err := Listeners(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[int][]Listener{
		443:  {{Address: "0.0.0.0", Pid: 100, Process: "xray"}},
		8080: {{Address: "127.0.0.1", Pid: 200, Process: "nginx"}},
		80:   {{Address: "::"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Listeners = %+v, want %+v", got, want)
	}
}

func TestListenersSaysSocketTablesCannotBeReadInsteadOfReportingEveryPortFree(t *testing.T) {
	if _, err := Listeners(t.TempDir()); err == nil {
		t.Fatal("an unreadable /proc must be an error, or every port would look free")
	}
}

func TestCheckListsEveryCloudflarePortHTTPFirstAndCallsThemFreeWhenNothingHoldsThem(t *testing.T) {
	got := Check(nil, nil)
	var ports []int
	for _, p := range got {
		ports = append(ports, p.Port)
		if !p.Free || p.Listening || len(p.Holders) != 0 {
			t.Fatalf("port %d = %+v, want free", p.Port, p)
		}
	}
	want := []int{80, 8080, 8880, 2052, 2082, 2086, 2095, 443, 2053, 2083, 2087, 2096, 8443}
	if !reflect.DeepEqual(ports, want) {
		t.Fatalf("ports = %v, want %v", ports, want)
	}
	if got[0].Scheme != "http" || got[7].Scheme != "https" {
		t.Fatalf("schemes = %q and %q, want http for 80 and https for 443", got[0].Scheme, got[7].Scheme)
	}
}

func TestCheckNamesWhoHoldsAPortAndKeepsAReservedPortThatNothingListensOn(t *testing.T) {
	listeners := map[int][]Listener{
		443:  {{Address: "0.0.0.0", Pid: 100, Process: "xray"}},
		8080: {{Address: "127.0.0.1", Pid: 200, Process: "nginx"}},
	}
	owners := map[int][]Owner{
		443:  {{Kind: "inbound", Name: "VLESS-443"}},
		2053: {{Kind: "inbound", Name: "Paused"}},
	}
	byPort := map[int]PortStatus{}
	for _, p := range Check(listeners, owners) {
		byPort[p.Port] = p
	}
	if p := byPort[443]; p.Free || !p.Listening || !reflect.DeepEqual(p.Holders, []PortHolder{
		{Kind: "inbound", Name: "VLESS-443", Process: "xray", Pid: 100, Address: "0.0.0.0"},
	}) {
		t.Fatalf("443 = %+v, want the inbound named with the program holding it", p)
	}
	if p := byPort[8080]; p.Free || !p.Listening || !reflect.DeepEqual(p.Holders, []PortHolder{
		{Kind: "process", Name: "nginx", Process: "nginx", Pid: 200, Address: "127.0.0.1"},
	}) {
		t.Fatalf("8080 = %+v, want the foreign program named", p)
	}
	if p := byPort[2053]; p.Free || p.Listening || len(p.Holders) != 1 || p.Holders[0].Name != "Paused" {
		t.Fatalf("2053 = %+v, want it reserved by the paused inbound but not listening", p)
	}
	if p := byPort[2096]; !p.Free {
		t.Fatalf("2096 = %+v, want free", p)
	}
}
