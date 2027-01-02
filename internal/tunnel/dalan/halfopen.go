package dalan

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// halfOpenLeast is above the few that scanners of the internet leave behind.
	halfOpenLeast = 3
	halfOpenEvery = 5 * time.Second
	synReceived   = "03"
)

// halfOpen counts the connections to a port that began but never finished, and names the address of most of them.
func halfOpen(port int) (count int, from netip.Addr) {
	by := map[netip.Addr]int{}
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(name)
		if err != nil { // not Linux
			continue
		}
		for lines := bufio.NewScanner(f); lines.Scan(); {
			w := strings.Fields(lines.Text())
			if len(w) < 4 || w[3] != synReceived {
				continue
			}
			_, local, _ := strings.Cut(w[1], ":")
			if n, err := strconv.ParseUint(local, 16, 16); err != nil || int(n) != port {
				continue
			}
			remote, _, _ := strings.Cut(w[2], ":")
			if a, ok := procAddr(remote); ok {
				count++
				by[a]++
			}
		}
		_ = f.Close()
	}
	for a, n := range by {
		if n > by[from] {
			from = a
		}
	}
	return count, from
}

// procAddr reads an address as the kernel prints it: in words of four bytes in the order of this machine.
func procAddr(s string) (netip.Addr, bool) {
	b, err := hex.DecodeString(s)
	if err != nil || len(b)%4 != 0 {
		return netip.Addr{}, false
	}
	for word := range slices.Chunk(b, 4) {
		binary.NativeEndian.PutUint32(word, binary.BigEndian.Uint32(word))
	}
	a, ok := netip.AddrFromSlice(b)
	return a.Unmap(), ok
}

// unanswered says for a way that opens towards this end why it is closed, as far as this server can see.
func (t *tunnel) unanswered() string {
	if t.cfg.Listen == "" || !t.cfg.uses(pathHTTPS) {
		return ""
	}
	if time.Since(t.looked) > halfOpenEvery {
		t.looked, t.halfOpen = time.Now(), ""
		_, p, _ := net.SplitHostPort(t.cfg.Listen)
		port, _ := strconv.Atoi(p)
		if n, from := halfOpen(port); n >= halfOpenLeast {
			t.halfOpen = fmt.Sprintf("%d connections to port %d of this server began but never finished, most of them from %s: what this server answers does not get there", n, port, from)
		}
	}
	return t.halfOpen
}
