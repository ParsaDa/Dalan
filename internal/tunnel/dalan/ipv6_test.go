package dalan

import (
	"net"
	"testing"
)

// Some filters of January 2027 freeze IPv4 connections only, so a server with IPv6 can be dialled over it.
func TestHTTPSRunsOverIPv6(t *testing.T) {
	l, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 here:", err)
	}
	_ = l.Close()
	e := newEnds(t, 1)
	_, port, _ := net.SplitHostPort(l.Addr().String())
	e.entry.Listen, e.exit.Dial = ":"+port, l.Addr().String()
	e.entry.Domain, e.exit.Domain = "2001:db8::1", "2001:db8::1" // a server without a name goes by its address
	start(t, e.entry)
	start(t, e.exit)
	echoes(t, dialUser(t, e.user), noise(1<<20), nil)
}
