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
	own := 0
	if except > 0 {
		t, err := s.get(except)
		if err != nil {
			return out, err
		}
		if t.Engine == model.TunnelEngineDalan && tunnel.TakesPort(*t) {
			own = t.Port
		}
	}
	for _, port := range ports {
		by := portOwnerExcept(port, except)
		if on := open[port]; by == "" && len(on) > 0 && port != own {
			by = programName(on[0])
		}
		out.HTTPS = append(out.HTTPS, PortChoice{Ports: strconv.Itoa(port), Free: by == "", By: by})
	}
	for _, r := range ranges {
		first, last, err := dalan.ParseUDPPorts(r)
		if err != nil {
			return out, err
		}
		by, err := ownerInRange(first, last, except)
		if err != nil {
			return out, err
		}
		out.UDP = append(out.UDP, PortChoice{Ports: r, Free: by == "", By: by})
	}
	if err := forwarder.DalanPingProbe(); err != nil {
		out.PingError = fmt.Sprintf("ping cannot be used on this server: %v", err)
	}
	return out, nil
}
