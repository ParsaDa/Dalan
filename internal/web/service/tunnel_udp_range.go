package service

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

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
	others, err := listeningTunnels(database.GetDB(), except)
	if err != nil {
		return err
	}
	inUse := map[string]bool{}
	for _, o := range others {
		first, last, ok := forwarder.DalanUDPRange(o)
		if !ok {
			continue
		}
		ports := fmt.Sprintf("%d-%d", first, last)
		if o.Port == t.Port { // tunnels on one shared port keep one range as well
			t.Options[udpRangeOption] = ports
			return nil
		}
		inUse[ports] = true
	}
	ranges := forwarder.DalanUDPRanges(t.RelayPort)
	slices.SortStableFunc(ranges, func(a, b string) int { // a range of its own first, a shared one after that
		return cmp.Compare(btoi(inUse[a]), btoi(inUse[b]))
	})
	for _, ports := range ranges {
		t.Options[udpRangeOption] = ports
		first, last, _ := forwarder.DalanUDPRange(*t)
		owner, _, err := ownerInRange(first, last, except)
		if err != nil {
			return err
		}
		if owner == "" {
			return nil
		}
	}
	return errors.New("every range of UDP ports that Dalan picks from is partly used on this server; type a free range yourself")
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func checkUDPRangeFree(t model.ServerTunnel, except int) error {
	first, last, ok := forwarder.DalanUDPRange(t)
	if !ok {
		return nil
	}
	owner, _, err := ownerInRange(first, last, except)
	if err == nil && owner != "" {
		err = fmt.Errorf("the UDP ports %d-%d are partly used on this server by %s; choose another range", first, last, owner)
	}
	return err
}

// ownerInRange names what keeps a Dalan tunnel from the UDP ports first to last. Other Dalan tunnels on exactly
// these ports share them and are returned by name instead.
func ownerInRange(first, last, except int) (owner string, shared []string, err error) {
	db := database.GetDB()
	var ports []int
	err = db.Model(&model.Inbound{}).Where("node_id IS NULL AND port BETWEEN ? AND ?", first, last).Limit(1).Pluck("port", &ports).Error
	if err != nil {
		return "", nil, err
	}
	if len(ports) > 0 {
		owner, err = inboundOnPort(ports[0])
		return owner, nil, err
	}
	tunnels, err := listeningTunnels(db, except)
	if err != nil {
		return "", nil, err
	}
	for _, t := range tunnels {
		from, to, ok := forwarder.DalanUDPRange(t)
		if ok && from == first && to == last {
			shared = append(shared, t.Name)
			continue
		}
		inside := func(port int) bool { return port >= first && port <= last }
		if slices.ContainsFunc(tunnel.TakenPorts(t), inside) || ok && from <= last && to >= first {
			return fmt.Sprintf("the tunnel %q", t.Name), nil, nil
		}
	}
	if len(shared) > 0 {
		return "", shared, nil
	}
	owner, err = programInRange(db, first, last, except)
	return owner, nil, err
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

// rangeOver names the tunnel whose range of ports on this server includes port: of UDP ports, or of raw ones.
func rangeOver(db *gorm.DB, port int, ports func(model.ServerTunnel) (first, last int, ok bool)) (string, error) {
	tunnels, err := listeningTunnels(db, 0)
	if err != nil {
		return "", err
	}
	for _, t := range tunnels {
		if first, last, ok := ports(t); ok && port >= first && port <= last {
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
