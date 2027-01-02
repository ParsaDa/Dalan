package dalan

import (
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestStatusTellsOfConnectionsThatNeverFinish(t *testing.T) {
	needRaw(t)
	e := newEnds(t, 1)
	e.entry.CDN = "cdn.example.com"
	e.entry.Status = filepath.Join(t.TempDir(), "entry")
	start(t, e.entry)
	waitStatus(t, e.entry.Status, func(*DalanStatus) bool { return true })
	to := netip.MustParseAddrPort(e.entry.Listen)
	first := freeRange(t, 4)
	out, err := unix.Socket(unix.AF_INET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.IPPROTO_RAW)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(out)
	for port := first; port < first+4; port++ { // the guard drops what comes back, as a cut way would
		g, err := guard(t.Context(), "127.0.0.1", port)
		if err != nil {
			t.Fatal(err)
		}
		defer g.Close()
		syn := segmentOf(to.Addr(), to, uint16(port), rawFlow{}, 0x02, nil)
		if err := unix.Sendto(out, syn, 0, &unix.SockaddrInet4{Addr: to.Addr().As4()}); err != nil {
			t.Fatal(err)
		}
	}
	st := waitStatus(t, e.entry.Status, func(s *DalanStatus) bool { return s.Ways[1].Error != "" })
	if w := st.Ways[1]; w.Way != pathCDN || !strings.HasPrefix(w.Error, "4 connections to port "+strconv.Itoa(int(to.Port()))) || !strings.Contains(w.Error, "127.0.0.1") {
		t.Fatalf("four connections that never finish are reported as %+v", w)
	}
}
