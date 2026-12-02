package service

import (
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/portcheck"
)

const (
	ownerInbound      = "inbound"
	ownerPanel        = "panel"
	ownerSubscription = "subscription"
)

// PortCheckService reports which Cloudflare-proxied ports this server's own sockets and inbounds hold.
type PortCheckService struct {
	settingService SettingService
}

// Check lists the Cloudflare ports with what holds each. Inbounds assigned to a node run on that node, so
// only this server's own are counted.
func (s *PortCheckService) Check() ([]portcheck.PortStatus, error) {
	listeners, err := portcheck.Listeners("/proc")
	if err != nil {
		return nil, err
	}
	var inbounds []*model.Inbound
	if err := database.GetDB().Where("node_id IS NULL").Find(&inbounds).Error; err != nil {
		return nil, err
	}
	panelPort, err := s.settingService.GetPort()
	if err != nil {
		return nil, err
	}
	subEnabled, err := s.settingService.GetSubEnable()
	if err != nil {
		return nil, err
	}
	subPort := 0
	if subEnabled {
		if subPort, err = s.settingService.GetSubPort(); err != nil {
			return nil, err
		}
	}
	return portcheck.Check(listeners, portOwners(inbounds, panelPort, subPort, subEnabled)), nil
}

// portOwners maps a port to what the panel itself set up on it. UDP-only inbounds never take a TCP port
// and node-hosted ones live on another machine, so neither counts.
func portOwners(inbounds []*model.Inbound, panelPort, subPort int, subEnabled bool) map[int][]portcheck.Owner {
	owners := map[int][]portcheck.Owner{}
	add := func(port int, kind, name string) {
		owners[port] = append(owners[port], portcheck.Owner{Kind: kind, Name: name})
	}
	for _, in := range inbounds {
		if in.NodeID != nil || inboundTransports(in.Protocol, in.StreamSettings, in.Settings)&transportTCP == 0 {
			continue
		}
		name := in.Remark
		if name == "" {
			name = in.Tag
		}
		add(in.Port, ownerInbound, name)
	}
	add(panelPort, ownerPanel, ownerPanel)
	if subEnabled {
		add(subPort, ownerSubscription, ownerSubscription)
	}
	return owners
}
