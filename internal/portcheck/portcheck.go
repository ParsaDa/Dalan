// Package portcheck reports which of the ports Cloudflare proxies this server already uses, and by what.
package portcheck

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	SchemeHTTP  = "http"
	SchemeHTTPS = "https"

	// Holder kinds besides the ones the caller names for its own owners.
	KindProcess = "process"

	NetworkTCP = "tcp"
	NetworkUDP = "udp"
)

// cloudflarePorts are the ports Cloudflare proxies, plain HTTP first.
var cloudflarePorts = []struct {
	port   int
	scheme string
}{
	{80, SchemeHTTP},
	{8080, SchemeHTTP},
	{8880, SchemeHTTP},
	{2052, SchemeHTTP},
	{2082, SchemeHTTP},
	{2086, SchemeHTTP},
	{2095, SchemeHTTP},
	{443, SchemeHTTPS},
	{2053, SchemeHTTPS},
	{2083, SchemeHTTPS},
	{2087, SchemeHTTPS},
	{2096, SchemeHTTPS},
	{8443, SchemeHTTPS},
}

// Listener is one TCP socket in the LISTEN state; Pid is 0 and Process empty when the program holding it
// cannot be read, which takes root.
type Listener struct {
	Address string
	Pid     int
	Process string
}

// Owner is something Dalan itself has set up on a port, such as an inbound or the panel.
type Owner struct {
	Kind string
	Name string
}

// PortHolder is one thing that holds a port.
type PortHolder struct {
	Kind    string `json:"kind" example:"inbound"`
	Name    string `json:"name" example:"VLESS-443"`
	Process string `json:"process,omitempty" example:"xray"`
	Pid     int    `json:"pid,omitempty" example:"812"`
	Address string `json:"address,omitempty" example:"0.0.0.0"`
}

// PortStatus is the state of one Cloudflare port on this server.
type PortStatus struct {
	Port      int          `json:"port" example:"443"`
	Scheme    string       `json:"scheme" example:"https"`
	Free      bool         `json:"free" example:"false"`
	Listening bool         `json:"listening" example:"true"`
	Holders   []PortHolder `json:"holders"`
}

// Check lists every Cloudflare port with whatever listens on it or is reserved there by an owner. A port with
// neither is free; a port only an owner holds is reserved, not listening.
func Check(listeners map[int][]Listener, owners map[int][]Owner) []PortStatus {
	out := make([]PortStatus, 0, len(cloudflarePorts))
	for _, cp := range cloudflarePorts {
		on, reserved := listeners[cp.port], owners[cp.port]
		p := PortStatus{Port: cp.port, Scheme: cp.scheme, Free: len(on) == 0 && len(reserved) == 0, Listening: len(on) > 0, Holders: []PortHolder{}}
		for _, o := range reserved {
			h := PortHolder{Kind: o.Kind, Name: o.Name}
			if len(on) > 0 {
				h.Process, h.Pid, h.Address = on[0].Process, on[0].Pid, on[0].Address
			}
			p.Holders = append(p.Holders, h)
		}
		if len(reserved) == 0 {
			for _, l := range on {
				name := l.Process
				if name == "" {
					name = "?"
				}
				p.Holders = append(p.Holders, PortHolder{Kind: KindProcess, Name: name, Process: l.Process, Pid: l.Pid, Address: l.Address})
			}
		}
		out = append(out, p)
	}
	return out
}

// waiting is the state of a socket that takes what arrives on its port; UDP has no LISTEN, only "unconnected".
var waiting = map[string]string{NetworkTCP: "0A", NetworkUDP: "07"}

// Listeners reads the TCP sockets in the LISTEN state from procRoot (/proc), by port, with the program that
// holds each one. It fails when the socket tables cannot be read, so an unreadable /proc never looks like free ports.
func Listeners(procRoot string) (map[int][]Listener, error) {
	return listeners(procRoot, NetworkTCP)
}

func listeners(procRoot, network string) (map[int][]Listener, error) {
	type socket struct {
		port    int
		address string
		inode   string
	}
	var sockets []socket
	read := false
	for _, table := range []string{"net/" + network, "net/" + network + "6"} {
		f, err := os.Open(filepath.Join(procRoot, table))
		if err != nil {
			continue
		}
		read = true
		sc := bufio.NewScanner(f)
		sc.Scan() // header
		for sc.Scan() {
			fields := strings.Fields(sc.Text())
			if len(fields) < 10 || fields[3] != waiting[network] {
				continue
			}
			addr, port, err := decodeEndpoint(fields[1])
			if err != nil {
				continue
			}
			sockets = append(sockets, socket{port, addr, fields[9]})
		}
		_ = f.Close()
	}
	if !read {
		return nil, fmt.Errorf("the socket tables under %s cannot be read; listening ports can only be checked on Linux", procRoot)
	}
	holders := socketHolders(procRoot)
	out := map[int][]Listener{}
	for _, s := range sockets {
		l := Listener{Address: s.address}
		if h, ok := holders[s.inode]; ok {
			l.Pid, l.Process = h.pid, h.process
		}
		out[s.port] = append(out[s.port], l)
	}
	return out, nil
}

type holder struct {
	pid     int
	process string
}

// socketHolders maps a socket inode to the program that has it open; links it cannot read are skipped.
func socketHolders(procRoot string) map[string]holder {
	out := map[string]holder{}
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return out
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		fds, err := os.ReadDir(filepath.Join(procRoot, e.Name(), "fd"))
		if err != nil {
			continue
		}
		var comm string
		if raw, err := os.ReadFile(filepath.Join(procRoot, e.Name(), "comm")); err == nil {
			comm = strings.TrimSpace(string(raw))
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(procRoot, e.Name(), "fd", fd.Name()))
			if err != nil || !strings.HasPrefix(target, "socket:[") {
				continue
			}
			inode := strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")
			if _, taken := out[inode]; !taken {
				out[inode] = holder{pid, comm}
			}
		}
	}
	return out
}

// decodeEndpoint reads a /proc/net/tcp "ADDRESS:PORT" field: the address is hex in the host's byte order
// one 32-bit word at a time, the port plain hex.
func decodeEndpoint(field string) (string, int, error) {
	raw, portHex, ok := strings.Cut(field, ":")
	if !ok {
		return "", 0, fmt.Errorf("malformed endpoint %q", field)
	}
	port, err := strconv.ParseUint(portHex, 16, 16)
	if err != nil {
		return "", 0, err
	}
	b, err := hex.DecodeString(raw)
	if err != nil || (len(b) != 4 && len(b) != 16) {
		return "", 0, fmt.Errorf("malformed address %q", raw)
	}
	for i := 0; i+3 < len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
	addr, _ := netip.AddrFromSlice(b)
	return addr.String(), int(port), nil
}
