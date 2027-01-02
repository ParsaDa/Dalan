package service

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/rakhsh"
)

// TunnelEdit holds the settings of a stored tunnel that can change. The entry end owns the shared ones (address,
// port, transports, forwarded ports, options) and the exit end owns its exit outbound and its own options.
type TunnelEdit struct {
	Address            string         `json:"address" example:"203.0.113.10"`
	Port               int            `json:"port" example:"8443"`
	Transport          string         `json:"transport" example:"wssmux"`
	FallbackTransports []string       `json:"fallbackTransports"`
	ForwardPorts       []string       `json:"forwardPorts"`
	AcceptUDP          bool           `json:"acceptUdp" example:"false"`
	Options            map[string]any `json:"options"`
	RouteInbounds      []string       `json:"routeInbounds"`
	ExitOutbound       string         `json:"exitOutbound" example:"direct"`
	// Backups are the ids of the Dalan tunnels that take over while this one is down; left out, they stay.
	Backups []int `json:"backups"`
}

// Update changes a tunnel in place. An entry end made for a node sends the node its end first, so a refusal
// there leaves both ends as they were.
func (s *TunnelService) Update(id int, edit TunnelEdit) (*model.ServerTunnel, error) {
	directMu.Lock()
	defer directMu.Unlock()
	t, err := s.get(id)
	if err != nil {
		return nil, err
	}
	if t.ManagePort > 0 {
		return nil, errManagementTunnel
	}
	next := *t
	next.Options = maps.Clone(t.Options)
	if t.Role == model.TunnelRoleBridge {
		err = applyExitEdit(t, &next, edit)
	} else {
		err = s.applyEntryEdit(t, &next, edit)
	}
	if err != nil {
		return nil, err
	}
	if err := s.commitEdit(t, &next); err != nil {
		return nil, err
	}
	return &next, nil
}

// commitEdit stores a changed tunnel, the node's end first when this panel made both.
func (s *TunnelService) commitEdit(old, next *model.ServerTunnel) error {
	both := old.Role == model.TunnelRolePortal && old.NodeId > 0
	if onlyLocal(*old, *next) {
		both = false
	}
	if both {
		if err := s.pushToNode(next); err != nil {
			return fmt.Errorf("the node did not take the change to tunnel %q: %w", old.Name, err)
		}
	}
	if err := database.GetDB().Save(next).Error; err != nil {
		if both {
			if pushErr := s.pushToNode(old); pushErr != nil {
				logger.Warning("tunnels: could not put back the node's end after a failed save:", pushErr)
			}
		}
		return err
	}
	s.applyChange()
	return nil
}

// onlyLocal says whether an edit changed nothing but what the entry end keeps to itself, which has to work while
// the node is down: that is when backups are chosen.
func onlyLocal(old, next model.ServerTunnel) bool {
	before := fmt.Sprint(old)
	if before == fmt.Sprint(next) {
		return false
	}
	next.Backups, next.RouteInbounds = old.Backups, old.RouteInbounds
	if old.Engine == model.TunnelEngineDalan && forwarder.Dials(old) { // the end that listens never asks a CDN
		next.Options, old.Options = withoutCDNAddresses(next.Options), withoutCDNAddresses(old.Options)
		before = fmt.Sprint(old)
	}
	if old.Engine == model.TunnelEngineDNS {
		next.DNS, next.Transport = old.DNS, old.Transport
	}
	return before == fmt.Sprint(next)
}

func applyExitEdit(old, next *model.ServerTunnel, edit TunnelEdit) error {
	next.ExitOutbound = strings.TrimSpace(edit.ExitOutbound)
	if next.Engine == model.TunnelEngineRakhsh {
		next.Options = maps.Clone(edit.Options)
		_, err := rakhsh.RenderConfig(*next, "")
		return err
	}
	if next.Engine != model.TunnelEngineBackpack {
		return nil
	}
	next.Options = maps.Clone(edit.Options)
	if public, ok := old.Options["tls_public"]; ok {
		if next.Options == nil {
			next.Options = map[string]any{}
		}
		next.Options["tls_public"] = public
	}
	if next.Mode == model.TunnelModeDirect {
		return keepLinkAddresses(next, old.Options)
	}
	// Rendering is the engine's own validation of the options.
	_, err := backpack.RenderConfig(*next, "")
	return err
}

// keepLinkAddresses leaves the pair of tunnel addresses as stored: both ends agree on them at setup.
func keepLinkAddresses(next *model.ServerTunnel, stored map[string]any) error {
	if next.Options == nil {
		next.Options = map[string]any{}
	}
	for _, key := range []string{"local_ip", "peer_ip"} {
		if _, ok := next.Options[key]; !ok {
			next.Options[key] = stored[key]
		}
	}
	_, err := backpack.RenderConfig(*next, "")
	return err
}

func (s *TunnelService) applyEntryEdit(old, next *model.ServerTunnel, edit TunnelEdit) error {
	next.Address, next.Port = strings.TrimSpace(edit.Address), edit.Port
	if next.Address == "" {
		return errors.New("tunnel address is required")
	}
	if next.Port < 1 || next.Port > 65535 {
		return fmt.Errorf("tunnel port %d is out of range", next.Port)
	}
	next.RouteInbounds = edit.RouteInbounds
	if edit.Backups != nil {
		next.Backups = edit.Backups
		if err := s.checkBackups(*next); err != nil {
			return err
		}
	}
	// The port of a direct download belongs to its switch, so an edit of the tunnel cannot drop or repeat it.
	if old.Direct != nil {
		edit.ForwardPorts = withDirectForward(edit.ForwardPorts, old.Direct, old.Direct)
	}
	switch next.Engine {
	case model.TunnelEngineRakhsh:
		next.ForwardPorts, next.Options = edit.ForwardPorts, maps.Clone(edit.Options)
		next.Transport = edit.Transport
		if _, err := rakhsh.RenderConfig(*next, ""); err != nil {
			return err
		}
		if err := s.checkLinkAddressesFree(next, old.Id); err != nil {
			return err
		}
	case model.TunnelEngineBackpack:
		next.ForwardPorts, next.AcceptUDP = edit.ForwardPorts, edit.AcceptUDP
		next.Options = maps.Clone(edit.Options)
		if next.Mode != model.TunnelModeDirect {
			next.Transport, next.FallbackTransports = edit.Transport, edit.FallbackTransports
		} else if err := keepLinkAddresses(next, old.Options); err != nil {
			return err
		}
	default:
		if _, ok := forwarder.ByID(next.Engine); !ok {
			break
		}
		next.ForwardPorts, next.Options, next.Transport = edit.ForwardPorts, maps.Clone(edit.Options), edit.Transport
		if err := chooseUDPRange(next, old.Id); err != nil {
			return err
		}
		if err := forwarder.CheckMethods(*next); err != nil {
			return err
		}
		if err := forwarder.Validate(*next); err != nil {
			return err
		}
	}
	if next.Engine == model.TunnelEngineBackpack {
		if _, err := backpack.RenderConfig(*next, ""); err != nil {
			return err
		}
	}
	if old.Direct != nil {
		if err := directBlocked(next); err != nil {
			return err
		}
	}
	if err := s.refuseChangeWhileCarrying(old, next); err != nil {
		return err
	}
	if tunnel.ListensOnPort(*next) {
		if err := checkUDPRangeFree(*next, old.Id); err != nil {
			return err
		}
	}
	own := tunnel.TakenPorts(*old)
	fresh := slices.DeleteFunc(tunnel.TakenPorts(*next), func(port int) bool { return slices.Contains(own, port) })
	return s.checkPortsFree(*next, fresh)
}

// A node's management rides on the tunnel's address, port and identity, so those stay while it does.
func (s *TunnelService) refuseChangeWhileCarrying(old, next *model.ServerTunnel) error {
	if old.Address == next.Address && old.Port == next.Port && old.Transport == next.Transport {
		return nil
	}
	var carried []string
	if err := database.GetDB().Model(&model.ServerTunnel{}).Where("parent_id = ?", old.Id).Pluck("name", &carried).Error; err != nil {
		return err
	}
	if len(carried) > 0 {
		return fmt.Errorf("this tunnel carries the management of %s; its address, port and transport cannot change", strings.Join(carried, ", "))
	}
	return nil
}

// pushToNode sends the node the current setup link; the node updates its end of the same name in place.
func (s *TunnelService) pushToNode(portal *model.ServerTunnel) error {
	remote, err := s.remoteFor(portal.NodeId)
	if err != nil {
		return err
	}
	link, err := tunnel.SetupLink(*portal)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), nodeCallTimeout)
	defer cancel()
	_, err = remote.ImportTunnel(ctx, link, "")
	return err
}

// updateDialingEnd applies a newer setup link to the stored dialing end of the same name.
func (s *TunnelService) updateDialingEnd(existing *model.ServerTunnel, fresh model.ServerTunnel) (*model.ServerTunnel, error) {
	if existing.Role != model.TunnelRoleBridge || existing.ManagePort > 0 {
		return nil, fmt.Errorf("a tunnel named %q already exists", existing.Name)
	}
	if fresh.RelayPort != existing.RelayPort && fresh.RelayPort > 0 {
		if err := s.checkRelayPortFree(fresh.RelayPort); err != nil {
			return nil, err
		}
	}
	if err := s.checkLinkAddressesFree(&fresh, existing.Id); err != nil {
		return nil, err
	}
	if fresh.ExitOutbound == "" {
		fresh.ExitOutbound = existing.ExitOutbound
	}
	keepFoundAddresses(existing, &fresh)
	fresh.Id, fresh.Enable = existing.Id, existing.Enable
	if err := database.GetDB().Save(&fresh).Error; err != nil {
		return nil, err
	}
	s.applyChange()
	return &fresh, nil
}
