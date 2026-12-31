package service

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/portcheck"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

// dalanHTTPSPorts are the ports HTTPS is expected on, the least noticeable first.
var dalanHTTPSPorts = []int{443, 8443, 2053, 2083, 2087, 2096}

// offeredRanges is how many of the UDP ranges Dalan picks from are offered.
const offeredRanges = 6

// PortChoice is a port or a range of ports for a tunnel, and whether this server still has it free.
type PortChoice struct {
	Ports string `json:"ports" example:"443"`
	Free  bool   `json:"free" example:"false"`
	// By names what holds it, when it is not free.
	By string `json:"by" example:"the inbound \"main\""`
	// SharedWith names the Dalan tunnels that already listen there; a new one may join them.
	SharedWith []string `json:"sharedWith" example:"[\"de1\",\"fi1\"]"`
}

// DalanPortChoices are the ports to pick from for a Dalan tunnel that listens on this server, best first.
type DalanPortChoices struct {
	HTTPS []PortChoice `json:"https"`
	UDP   []PortChoice `json:"udp"`
	// PingError says why this server cannot use the ping way, which has no port; empty when it can.
	PingError string `json:"pingError" example:""`
}

// DalanPorts checks the suggested ports, and a typed port and UDP range unless they are empty. The tunnel
// except is the one being edited: its own ports count as free.
func (s *TunnelService) DalanPorts(typedPort, typedRange string, except int) (DalanPortChoices, error) {
	var out DalanPortChoices
	ports := slices.Clone(dalanHTTPSPorts)
	if typedPort != "" {
		port, err := strconv.Atoi(typedPort)
		if err != nil || port < 1 || port > 65535 {
			return out, fmt.Errorf("%q is not a port", typedPort)
		}
		if !slices.Contains(ports, port) {
			ports = append(ports, port)
		}
	}
	ranges := forwarder.DalanUDPRanges(0)[:offeredRanges]
	if typedRange != "" {
		if _, _, err := dalan.ParseUDPPorts(typedRange); err != nil {
			return out, err
		}
		if !slices.Contains(ranges, typedRange) {
			ranges = append(ranges, typedRange)
		}
	}
	open, err := portcheck.Open(portcheck.NetworkTCP)
	if err != nil {
		return out, err
	}
	var own []int
	if except > 0 {
		t, err := s.get(except)
		if err != nil {
			return out, err
		}
		if t.Engine == model.TunnelEngineDalan {
			own = tunnel.TakenPorts(*t)
		}
	}
	for _, port := range ports {
		choice := PortChoice{Ports: strconv.Itoa(port), SharedWith: []string{}}
		on, err := tunnelsOnPort(port, except)
		if err != nil {
			return out, err
		}
		for i, t := range on {
			if t.Engine != model.TunnelEngineDalan {
				choice.By, choice.SharedWith = nameOfFirst(on[i:]), []string{}
				break
			}
			choice.SharedWith = append(choice.SharedWith, t.Name)
		}
		if choice.By == "" {
			choice.By = otherPortOwner(port)
		}
		if holders := open[port]; choice.By == "" && len(holders) > 0 && len(on) == 0 && !slices.Contains(own, port) {
			choice.By = programName(holders[0])
		}
		choice.Free = choice.By == ""
		out.HTTPS = append(out.HTTPS, choice)
	}
	for _, r := range ranges {
		first, last, err := dalan.ParseUDPPorts(r)
		if err != nil {
			return out, err
		}
		by, shared, err := ownerInRange(first, last, except)
		if err != nil {
			return out, err
		}
		out.UDP = append(out.UDP, PortChoice{Ports: r, Free: by == "", By: by, SharedWith: append([]string{}, shared...)})
	}
	if err := forwarder.DalanPingProbe(); err != nil {
		out.PingError = fmt.Sprintf("ping cannot be used on this server: %v", err)
	}
	return out, nil
}
