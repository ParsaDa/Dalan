package service

import (
	"cmp"
	"encoding/json"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// Whether the other server of a config-made reverse tunnel is connected; only this server's core can tell.
const (
	ReverseStateConnected = "connected"
	ReverseStateWaiting   = "waiting"
	ReverseStateUnknown   = "unknown"
)

// ConfigReverseTunnel is one end of a reverse tunnel made with a VLESS config and not on the Tunnels page: a
// portal is a client of an inbound, whose tag is an outbound; a bridge is an outbound that dials the portal.
type ConfigReverseTunnel struct {
	Tag    string `json:"tag" example:"reverse-ir"`
	Role   string `json:"role" example:"portal"`
	Enable bool   `json:"enable" example:"true"`
	State  string `json:"state" example:"connected"`

	InboundId     int    `json:"inboundId" example:"1"`
	InboundTag    string `json:"inboundTag" example:"in-443-tcp"`
	InboundRemark string `json:"inboundRemark" example:"Germany"`
	NodeId        int    `json:"nodeId" example:"0"`
	ClientEmail   string `json:"clientEmail" example:"bridge@ir"`

	OutboundTag string `json:"outboundTag" example:"to-portal"`
	Address     string `json:"address" example:"203.0.113.10:443"`

	Up   int64 `json:"up" example:"1024"`
	Down int64 `json:"down" example:"2048"`
}

type reverseSettings struct {
	Reverse *model.ClientReverse `json:"reverse"`
}

func (r reverseSettings) tag() string {
	if r.Reverse == nil {
		return ""
	}
	return strings.TrimSpace(r.Reverse.Tag)
}

// ConfigReverseTunnels finds the reverse tunnels made with configs by their reverse tag, entries first.
func (s *TunnelService) ConfigReverseTunnels() ([]ConfigReverseTunnel, error) {
	out, err := reversePortals()
	if err != nil {
		return nil, err
	}
	template, err := (&SettingService{}).GetXrayConfigTemplate()
	if err != nil {
		return nil, err
	}
	out = append(out, reverseBridges(template)...)
	if len(out) == 0 {
		return out, nil
	}
	var rows []model.OutboundTraffics
	if err := database.GetDB().Find(&rows).Error; err != nil {
		return nil, err
	}
	byTag := make(map[string]model.OutboundTraffics, len(rows))
	for _, r := range rows {
		byTag[r.Tag] = r
	}
	live, asked := s.xrayService.OutboundTags()
	for i := range out {
		t := &out[i]
		if t.Role != model.TunnelRolePortal || t.NodeId != 0 {
			continue
		}
		t.Up, t.Down = byTag[t.Tag].Up, byTag[t.Tag].Down
		if !asked {
			continue
		}
		t.State = ReverseStateWaiting
		if t.Enable && slices.Contains(live, t.Tag) {
			t.State = ReverseStateConnected
		}
	}
	return out, nil
}

func reversePortals() ([]ConfigReverseTunnel, error) {
	var inbounds []model.Inbound
	if err := database.GetDB().Where("protocol = ?", model.VLESS).Order("id").Find(&inbounds).Error; err != nil {
		return nil, err
	}
	out := []ConfigReverseTunnel{}
	for _, in := range inbounds {
		var settings struct {
			Clients []struct {
				reverseSettings
				Email  string `json:"email"`
				Enable *bool  `json:"enable"`
			} `json:"clients"`
		}
		if json.Unmarshal([]byte(in.Settings), &settings) != nil {
			continue
		}
		for _, c := range settings.Clients {
			if c.tag() == "" {
				continue
			}
			t := ConfigReverseTunnel{
				Tag: c.tag(), Role: model.TunnelRolePortal, State: ReverseStateUnknown,
				Enable:    in.Enable && (c.Enable == nil || *c.Enable),
				InboundId: in.Id, InboundTag: in.Tag, InboundRemark: in.Remark, ClientEmail: c.Email,
			}
			if in.NodeID != nil {
				t.NodeId = *in.NodeID
			}
			out = append(out, t)
		}
	}
	return out, nil
}

// reverseBridges reads the outbounds of the Xray template, whose server is written flat or under vnext.
func reverseBridges(template string) []ConfigReverseTunnel {
	type endpoint struct {
		reverseSettings
		Address string            `json:"address"`
		Port    int               `json:"port"`
		Users   []reverseSettings `json:"users"`
	}
	var config struct {
		Outbounds []struct {
			Tag      string `json:"tag"`
			Protocol string `json:"protocol"`
			Settings struct {
				endpoint
				Vnext []endpoint `json:"vnext"`
			} `json:"settings"`
		} `json:"outbounds"`
	}
	if json.Unmarshal([]byte(template), &config) != nil {
		return nil
	}
	var out []ConfigReverseTunnel
	for _, o := range config.Outbounds {
		if o.Protocol != string(model.VLESS) {
			continue
		}
		server := o.Settings.endpoint
		tag := server.tag()
		for _, v := range o.Settings.Vnext {
			for _, u := range v.Users {
				if tag == "" && u.tag() != "" {
					tag, server = u.tag(), v
				}
			}
		}
		if tag == "" {
			continue
		}
		out = append(out, ConfigReverseTunnel{
			Tag: tag, Role: model.TunnelRoleBridge, Enable: true, State: ReverseStateUnknown, OutboundTag: o.Tag,
			Address: net.JoinHostPort(cmp.Or(server.Address, "?"), strconv.Itoa(server.Port)),
		})
	}
	return out
}
