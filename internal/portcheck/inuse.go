package portcheck

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
)

// NameOf names what the panel itself set up on a port, or returns "". Set from the web layer.
var NameOf func(port int) string

// procRoot is replaced by tests.
var procRoot = "/proc"

// InUse says that a port is taken, and by whom as far as this server can tell.
type InUse struct {
	Network string
	Port    int
	// Owner is the panel's own name for it, such as an inbound; empty for another program.
	Owner   string
	Process string
	Pid     int
	cause   error
}

func (e *InUse) Unwrap() error { return e.cause }

func (e *InUse) Error() string {
	where := fmt.Sprintf("%s port %d is busy: ", strings.ToUpper(e.Network), e.Port)
	program := ""
	if e.Process != "" {
		program = fmt.Sprintf("%s, process %d", e.Process, e.Pid)
	}
	switch {
	case e.Owner != "" && program != "":
		return where + e.Owner + " is using it (" + program + ")"
	case e.Owner != "":
		return where + e.Owner + " is using it"
	case program != "":
		return where + "another program is using it (" + program + ")"
	}
	return where + "another program is using it"
}

// Held returns who listens on a port, or nil when nothing does or the server cannot tell.
func Held(network string, port int) *InUse {
	if waiting[network] == "" || port <= 0 {
		return nil
	}
	open, err := listeners(procRoot, network)
	if err != nil || len(open[port]) == 0 {
		return nil
	}
	return named(&InUse{Network: network, Port: port, Process: open[port][0].Process, Pid: open[port][0].Pid, cause: syscall.EADDRINUSE})
}

// Open lists the sockets that wait on a port of this server, by port, for a check of many ports at once.
func Open(network string) (map[int][]Listener, error) { return listeners(procRoot, network) }

func named(e *InUse) *InUse {
	if NameOf != nil {
		e.Owner = NameOf(e.Port)
	}
	return e
}

// Explain names the holder when listening on a port failed because it is taken; any other error stays as it is.
func Explain(err error, network string, port int) error {
	if !errors.Is(err, syscall.EADDRINUSE) {
		return err
	}
	if held := Held(network, port); held != nil {
		return held
	}
	return named(&InUse{Network: network, Port: port, cause: err})
}
