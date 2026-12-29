package service

import (
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/portcheck"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

const udpRangeOption = "udpPorts"

// chooseUDPRange picks the UDP ports of a new Dalan tunnel away from everything this panel has set up. The
// choice is stored with the tunnel, so the setup link tells it to the other server.
func chooseUDPRange(t *model.ServerTunnel, except int) error {
	if _, _, ok := forwarder.DalanUDPRange(*t); !ok {
		return nil
	}
	if v, _ := t.Options[udpRangeOption].(string); v != "" {
		return nil
	}
	if t.Options == nil {
		t.Options = map[string]any{}
	}
	for _, ports := range forwarder.DalanUDPRanges(t.RelayPort) {
		t.Options[udpRangeOption] = ports
		first, last, _ := forwarder.DalanUDPRange(*t)
		owner, err := ownerInRange(first, last, except)
		if err != nil {
			return err
		}
		if owner == "" {
			return nil
		}
	}
	return errors.New("every range of UDP ports that Dalan picks from is partly used on this server; type a free range yourself")
}

func checkUDPRangeFree(t model.ServerTunnel, except int) error {
	first, last, ok := forwarder.DalanUDPRange(t)
	if !ok {
		return nil
	}
	owner, err := ownerInRange(first, last, except)
	if err == nil && owner != "" {
		err = fmt.Errorf("the UDP ports %d-%d are partly used on this server by %s; choose another range", first, last, owner)
	}
	return err
}

// ownerInRange names an inbound or a tunnel of this server that has a port between first and last.
func ownerInRange(first, last, except int) (string, error) {
	db := database.GetDB()
	var ports []int
	err := db.Model(&model.Inbound{}).Where("node_id IS NULL AND port BETWEEN ? AND ?", first, last).Limit(1).Pluck("port", &ports).Error
	if err != nil {
		return "", err
	}
	if len(ports) > 0 {
		return inboundOnPort(ports[0])
	}
	tunnels, err := listeningTunnels(db, except)
	if err != nil {
		return "", err
	}
	for _, t := range tunnels {
		from, to, ok := forwarder.DalanUDPRange(t)
		if tunnel.TakesPort(t) && t.Port >= first && t.Port <= last || ok && from <= last && to >= first {
			return fmt.Sprintf("the tunnel %q", t.Name), nil
		}
	}
	return programInRange(db, first, last, except)
}

// programInRange names a program outside this panel's own list that waits on a UDP port between first and last.
// The ports the edited tunnel already has are its own.
func programInRange(db *gorm.DB, first, last, except int) (string, error) {
	open, err := portcheck.Open(portcheck.NetworkUDP)
	if err != nil { // not Linux: the tunnel itself says so when a port is taken
		return "", nil
	}
	ownFirst, ownLast := 0, -1
	if except > 0 {
		var own model.ServerTunnel
		if err := db.First(&own, except).Error; err != nil {
			return "", err
		}
		if from, to, ok := forwarder.DalanUDPRange(own); ok && tunnel.ListensOnPort(own) {
			ownFirst, ownLast = from, to
		}
	}
	for port := first; port <= last; port++ {
		if on := open[port]; len(on) > 0 && (port < ownFirst || port > ownLast) {
			return fmt.Sprintf("%s on port %d", programName(on[0]), port), nil
		}
	}
	return "", nil
}

func programName(l portcheck.Listener) string {
	if l.Process == "" {
		return "another program"
	}
	return fmt.Sprintf("%s (process %d)", l.Process, l.Pid)
}

// udpRangeOver names the tunnel whose range of UDP ports on this server includes port.
func udpRangeOver(db *gorm.DB, port int) (string, error) {
	tunnels, err := listeningTunnels(db, 0)
	if err != nil {
		return "", err
	}
	for _, t := range tunnels {
		if first, last, ok := forwarder.DalanUDPRange(t); ok && port >= first && port <= last {
			return t.Name, nil
		}
	}
	return "", nil
}

func listeningTunnels(db *gorm.DB, except int) ([]model.ServerTunnel, error) {
	var tunnels, out []model.ServerTunnel
	if err := db.Where("id <> ? AND parent_id = 0", except).Find(&tunnels).Error; err != nil {
		return nil, err
	}
	for _, t := range tunnels {
		if tunnel.ListensOnPort(t) {
			out = append(out, t)
		}
	}
	return out, nil
}
