package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/portcheck"
	"github.com/mhsanaei/3x-ui/v3/internal/speedtest"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/backpack"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/carrier"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/engine"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/rakhsh"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/tunnelroute"

	"gorm.io/gorm"
)

// tunnelEngines and rakhshEngines run the BackPack and Rakhsh processes of this panel; tests replace them
// with ones on a fake engine.
var (
	tunnelEngines = backpack.NewSupervisor(
		filepath.Join(config.GetBinFolderPath(), "backpack"),
		filepath.Join(config.GetDBFolderPath(), "tunnels"),
	)
	rakhshEngines = rakhsh.NewSupervisor(
		filepath.Join(config.GetBinFolderPath(), "rakhsh"),
		filepath.Join(config.GetDBFolderPath(), "tunnels"),
	)
)

const engineInstallTimeout = 5 * time.Minute

// EngineInfo says whether an engine is on this server, which release is there (empty when
// it was placed by hand) and which one Dalan installs by default.
type EngineInfo struct {
	Engine    string `json:"engine" example:"backpack"`
	Installed bool   `json:"installed" example:"true"`
	Version   string `json:"version" example:"v2.1.0"`
	Pinned    string `json:"pinned" example:"v2.1.0"`
	// Tunnels counts the enabled tunnels this engine runs and Running how many of their processes are up.
	Tunnels int `json:"tunnels" example:"2"`
	Running int `json:"running" example:"2"`
}

// TunnelService stores the tunnel ends this panel owns and schedules Xray to pick up changes.
type TunnelService struct {
	xrayService XrayService
}

// TunnelOutbound is an entry tunnel as Xray routing sees it: an outbound that rules and balancers can target.
type TunnelOutbound struct {
	Id     int    `json:"id" example:"1"`
	Tag    string `json:"tag" example:"tunnel-de1"`
	Name   string `json:"name" example:"de1"`
	Engine string `json:"engine" example:"backpack"`
	Mode   string `json:"mode" example:"reverse"`
}

// RoutableOutbounds lists the enabled entry tunnels that exist as outbounds in the generated Xray config.
func (s *TunnelService) RoutableOutbounds() ([]TunnelOutbound, error) {
	tunnels, err := s.GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]TunnelOutbound, 0, len(tunnels))
	for _, t := range tunnels {
		if !tunnelroute.Routable(t) {
			continue
		}
		out = append(out, TunnelOutbound{Id: t.Id, Mode: t.Mode, Tag: tunnelroute.PortalOutboundTag(t.Name), Name: t.Name, Engine: t.Engine})
	}
	return out, nil
}

// ListWithTraffic returns every tunnel with the bytes its entry outbound has carried.
func (s *TunnelService) ListWithTraffic() ([]model.ServerTunnel, error) {
	tunnels, err := s.GetAll()
	if err != nil {
		return nil, err
	}
	var rows []model.OutboundTraffics
	if err := database.GetDB().Where("tag LIKE ?", tunnelroute.PortalOutboundTag("")+"%").Find(&rows).Error; err != nil {
		return nil, err
	}
	byTag := make(map[string]model.OutboundTraffics, len(rows))
	for _, r := range rows {
		byTag[r.Tag] = r
	}
	for i := range tunnels {
		if t := &tunnels[i]; tunnelroute.Routable(*t) {
			r := byTag[tunnelroute.PortalOutboundTag(t.Name)]
			t.Up, t.Down = r.Up, r.Down
		}
	}
	return tunnels, nil
}

func (s *TunnelService) GetAll() ([]model.ServerTunnel, error) {
	return listTunnels(database.GetDB())
}

func listTunnels(db *gorm.DB) ([]model.ServerTunnel, error) {
	var tunnels []model.ServerTunnel
	err := db.Order("id asc").Find(&tunnels).Error
	return tunnels, err
}

func (s *TunnelService) get(id int) (*model.ServerTunnel, error) {
	var t model.ServerTunnel
	if err := database.GetDB().First(&t, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("tunnel %d does not exist", id)
		}
		return nil, err
	}
	return &t, nil
}

func (s *TunnelService) create(t *model.ServerTunnel) error {
	db := database.GetDB()
	var count int64
	if err := db.Model(&model.ServerTunnel{}).Where("name = ?", t.Name).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("a tunnel with the name %q already exists", t.Name)
	}
	if err := s.checkPortsFree(*t, tunnel.TakenPorts(*t)); err != nil {
		return err
	}
	if tunnel.ListensOnPort(*t) {
		if err := checkUDPRangeFree(*t, 0); err != nil {
			return err
		}
	}
	if t.RelayPort > 0 {
		if err := s.checkRelayPortFree(t.RelayPort); err != nil {
			return err
		}
	}
	if err := s.checkHelperPortFree(*t); err != nil {
		return err
	}
	if err := s.checkLinkAddressesFree(t, 0); err != nil {
		return err
	}
	if err := db.Create(t).Error; err != nil {
		return err
	}
	s.applyChange()
	return nil
}

// checkPortsFree refuses ports of a listening end that something else on this server has, such as an inbound.
// Dalan tunnels share theirs, and so do DNS tunnels, because one process answers for all of them.
func (s *TunnelService) checkPortsFree(t model.ServerTunnel, ports []int) error {
	for _, port := range ports {
		on, err := tunnelsOnPort(port, t.Id)
		if err != nil {
			return err
		}
		owner := ""
		if !tunnel.SharesPort(t.Engine) {
			owner = nameOfFirst(on)
		} else if i := slices.IndexFunc(on, func(o model.ServerTunnel) bool { return o.Engine != t.Engine }); i >= 0 {
			owner = nameOfFirst(on[i:])
		}
		if owner == "" {
			if owner, err = inboundOnPort(port); err != nil {
				return err
			}
		}
		if owner != "" {
			return fmt.Errorf("port %d is already used on this server by %s", port, owner)
		}
		if len(on) > 0 { // the Dalan tunnels already there hold it, and this one joins them
			continue
		}
		if t.Engine == model.TunnelEngineDNS { // it gets along with a resolver on loopback, which most servers have
			if err := checkDNSPort(); err != nil {
				return err
			}
			continue
		}
		if held := portcheck.Held(tunnel.PortNetwork(t), port); held != nil {
			return held
		}
	}
	return nil
}

// tunnelsOnPort lists the tunnels that keep a port of this server, except the one with the id except.
func tunnelsOnPort(port, except int) ([]model.ServerTunnel, error) {
	var tunnels []model.ServerTunnel
	if err := database.GetDB().Where("id <> ? AND parent_id = 0", except).Order("id asc").Find(&tunnels).Error; err != nil {
		return nil, err
	}
	return slices.DeleteFunc(tunnels, func(t model.ServerTunnel) bool { return !slices.Contains(tunnel.TakenPorts(t), port) }), nil
}

func nameOfFirst(tunnels []model.ServerTunnel) string {
	if len(tunnels) == 0 {
		return ""
	}
	return fmt.Sprintf("the tunnel %q", tunnels[0].Name)
}

func inboundOnPort(port int) (string, error) {
	var inbounds []model.Inbound
	if err := database.GetDB().Where("node_id IS NULL AND port = ?", port).Limit(1).Find(&inbounds).Error; err != nil || len(inbounds) == 0 {
		return "", err
	}
	name := inbounds[0].Remark
	if name == "" {
		name = inbounds[0].Tag
	}
	return fmt.Sprintf("the inbound %q", name), nil
}

// PortOwner names what this panel itself set up on a port, for the messages about a busy one.
func PortOwner(port int) string {
	on, err := tunnelsOnPort(port, 0)
	if err != nil {
		return ""
	}
	if len(on) > 0 {
		return nameOfFirst(on)
	}
	return otherPortOwner(port)
}

// otherPortOwner names what this panel set up on a port apart from tunnels.
func otherPortOwner(port int) string {
	owner, err := inboundOnPort(port)
	if err != nil || owner != "" {
		return owner
	}
	settings := SettingService{}
	if panel, err := settings.GetPort(); err == nil && panel == port {
		return "this panel"
	}
	if sub, err := settings.GetSubPort(); err == nil && sub == port {
		if on, err := settings.GetSubEnable(); err == nil && on {
			return "the subscription server"
		}
	}
	return ""
}

var errRelayPortTaken = errors.New("relay port is already used on this server")

// A relay port is a loopback listener on both ends, so it cannot share a port with an inbound or another relay.
func (s *TunnelService) checkRelayPortFree(port int) error {
	db := database.GetDB()
	var count int64
	if err := db.Model(&model.ServerTunnel{}).Where("relay_port = ?", port).Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		if err := db.Model(&model.Inbound{}).Where("node_id IS NULL AND port = ?", port).Count(&count).Error; err != nil {
			return err
		}
	}
	if count > 0 {
		return fmt.Errorf("relay port %d: %w", port, errRelayPortTaken)
	}
	return nil
}

func helperPort(t model.ServerTunnel) int {
	if t.Engine != model.TunnelEngineBackpack {
		return 0
	}
	carrier, _ := t.Options["carrier"].(string)
	return backpack.HelperPort(t.Transport, carrier, t.UUID)
}

// The loopback port behind an HTTPS or MASQUE tunnel comes from its token; a clash is solved by a new token.
func (s *TunnelService) checkHelperPortFree(t model.ServerTunnel) error {
	port := helperPort(t)
	if port == 0 {
		return nil
	}
	others, err := s.GetAll()
	if err != nil {
		return err
	}
	for _, o := range others {
		if o.Id != t.Id && helperPort(o) == port {
			return fmt.Errorf("local port %d: %w", port, errRelayPortTaken)
		}
	}
	return nil
}

var errLinkAddressTaken = errors.New("tunnel link addresses are already used by another tunnel")

// Two tunnels with their own interface on one server need different addresses, or their interfaces would clash.
func (s *TunnelService) checkLinkAddressesFree(t *model.ServerTunnel, except int) error {
	mine := linkAddresses(*t)
	if len(mine) == 0 {
		return nil
	}
	taken, err := takenLinkAddresses(except)
	if err != nil {
		return err
	}
	for _, addr := range mine {
		if taken[addrHost(addr)] {
			return fmt.Errorf("%w: %s", errLinkAddressTaken, strings.Join(mine, " and "))
		}
	}
	return nil
}

func takenLinkAddresses(except int) (map[string]bool, error) {
	var others []model.ServerTunnel
	if err := database.GetDB().Where("id <> ?", except).Find(&others).Error; err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for _, o := range others {
		for _, addr := range linkAddresses(o) {
			taken[addrHost(addr)] = true
		}
	}
	return taken, nil
}

func addrHost(addr string) string {
	host, _, _ := strings.Cut(addr, "/")
	return host
}

// linkAddresses lists what a tunnel puts on its own network interface: BackPack's direct pair and
// Rakhsh's layer-3 pair. Other tunnels use none.
func linkAddresses(t model.ServerTunnel) []string {
	var out []string
	switch {
	case t.Engine == model.TunnelEngineBackpack && t.Mode == model.TunnelModeDirect:
		for _, key := range []string{"local_ip", "peer_ip"} {
			if v, _ := t.Options[key].(string); v != "" {
				out = append(out, v)
			}
		}
	case t.Engine == model.TunnelEngineRakhsh:
		if addr, _ := t.Options["l3_addr"].(string); addr != "" {
			out = append(out, addr)
			if mirrored, err := rakhsh.MirrorL3Addr(addr); err == nil {
				out = append(out, mirrored)
			}
		}
	}
	return out
}

// CreatePortal makes the listening end of a tunnel; routeInbounds are the local inbound tags that leave through it.
func (s *TunnelService) CreatePortal(spec tunnel.PortalSpec, routeInbounds []string) (*model.ServerTunnel, error) {
	taken, err := takenLinkAddresses(0)
	if err != nil {
		return nil, err
	}
	spec.LinkAddressTaken = func(address string) bool { return taken[address] }
	for attempt := 0; ; attempt++ {
		portal, err := tunnel.NewPortal(spec)
		if err != nil {
			return nil, err
		}
		portal.RouteInbounds = routeInbounds
		if err := chooseUDPRange(&portal, 0); err != nil {
			return nil, err
		}
		err = s.create(&portal)
		if errors.Is(err, errRelayPortTaken) && attempt < 5 {
			continue
		}
		if err != nil {
			return nil, err
		}
		return &portal, nil
	}
}

// Import makes the dialing end of a tunnel from the other panel's setup link. A link for a name that is
// already a dialing end updates that end in place, which is how an edit on the entry end reaches this one.
func (s *TunnelService) Import(link, exitOutbound string) (*model.ServerTunnel, error) {
	bridge, err := tunnel.ParseSetupLink(link)
	if err != nil {
		return nil, err
	}
	bridge.ExitOutbound = exitOutbound
	var existing model.ServerTunnel
	switch err := database.GetDB().Where("name = ?", bridge.Name).First(&existing).Error; {
	case err == nil:
		return s.updateDialingEnd(&existing, bridge)
	case !errors.Is(err, gorm.ErrRecordNotFound):
		return nil, err
	}
	if err := s.create(&bridge); err != nil {
		return nil, err
	}
	return &bridge, nil
}

func (s *TunnelService) SetupLink(id int) (string, error) {
	t, err := s.get(id)
	if err != nil {
		return "", err
	}
	if err := s.addMissingRelay(t); err != nil {
		return "", err
	}
	return tunnel.SetupLink(*t)
}

// addMissingRelay gives a tunnel made before 0.8.0 the relay its engine could not have then, so that importing
// the link again makes it an outbound.
func (s *TunnelService) addMissingRelay(t *model.ServerTunnel) error {
	direct := t.Engine == model.TunnelEngineBackpack && t.Mode == model.TunnelModeDirect
	if t.Role != model.TunnelRolePortal || t.RelayPort > 0 || t.ParentId > 0 || t.ManagePort > 0 ||
		(t.Engine != model.TunnelEngineCTunnel && !direct) {
		return nil
	}
	for range 5 {
		port, err := backpack.NewRelayPort()
		if err != nil {
			return err
		}
		if err := s.checkRelayPortFree(port); errors.Is(err, errRelayPortTaken) {
			continue
		} else if err != nil {
			return err
		}
		if err := database.GetDB().Model(t).Update("relay_port", port).Error; err != nil {
			return err
		}
		s.applyChange()
		return nil
	}
	return errRelayPortTaken
}

func (s *TunnelService) SetEnable(id int, enable bool) error {
	if _, err := s.get(id); err != nil {
		return err
	}
	if err := database.GetDB().Model(&model.ServerTunnel{}).Where("id = ?", id).Update("enable", enable).Error; err != nil {
		return err
	}
	s.applyChange()
	return nil
}

// Delete removes a tunnel; when this panel made the other end on a node, that end is removed first.
func (s *TunnelService) Delete(id int) error {
	t, err := s.get(id)
	if err != nil {
		return err
	}
	if err := s.refuseWhileInUse(t); err != nil {
		return err
	}
	if t.NodeId > 0 && t.Role == model.TunnelRolePortal {
		if err := s.deleteNodeEnd(t); err != nil {
			return fmt.Errorf("%w; remove only this end if the node is gone for good", err)
		}
	}
	return s.deleteLocal(t)
}

// DeleteHere removes this end only, for a tunnel whose node cannot be asked any more.
func (s *TunnelService) DeleteHere(id int) error {
	t, err := s.get(id)
	if err != nil {
		return err
	}
	return s.deleteLocal(t)
}

// refuseWhileInUse keeps a tunnel that a node's management still uses, before any end is touched.
func (s *TunnelService) refuseWhileInUse(t *model.ServerTunnel) error {
	if t.ManagePort > 0 && t.Role == model.TunnelRolePortal {
		return errManagementTunnel
	}
	var carried []string
	if err := database.GetDB().Model(&model.ServerTunnel{}).Where("parent_id = ?", t.Id).Pluck("name", &carried).Error; err != nil {
		return err
	}
	if len(carried) > 0 {
		return fmt.Errorf("this tunnel carries the management of %s; remove that node first", strings.Join(carried, ", "))
	}
	return nil
}

func (s *TunnelService) deleteLocal(t *model.ServerTunnel) error {
	if err := s.refuseWhileInUse(t); err != nil {
		return err
	}
	if err := deleteTunnelRow(t.Id); err != nil {
		return err
	}
	if directIsOn(t) {
		if _, err := (&InboundService{}).DelInbound(t.Direct.InboundId); err != nil {
			logger.Warning("tunnels: removing the direct download inbound of", t.Name, "failed:", err)
		}
	}
	probeHistory.Forget(t.Id)
	NewSpeedtestService().Forget(TunnelSpeedtest(t.Id))
	s.applyChange()
	return nil
}

var probeHistory = tunnel.NewHistory()

// Status probes a tunnel and adds the result to its last hour of latency.
func (s *TunnelService) Status(id int) (tunnel.Status, error) {
	st, err := s.probe(id)
	if err != nil {
		return st, err
	}
	st.History = probeHistory.Add(id, st, time.Now())
	st.Real = tunnelWatch.Get(id)
	if st.Connected && st.Real != nil && st.Real.Down && st.Real.Reason == tunnel.RealNoAnswer {
		// An engine that reconnects again and again calls itself connected whenever it is asked.
		st.Connected, st.Error = false, "the engine says it is connected, but nothing came back through the tunnel in the last checks: "+st.Real.Error
	}
	if tunnels, err := s.GetAll(); err == nil {
		st.StandIn = standInName(tunnels, id)
	}
	return st, nil
}

// probe sends one request through an entry tunnel and reports whether it came back, how fast and from where.
func (s *TunnelService) probe(id int) (tunnel.Status, error) {
	t, err := s.get(id)
	if err != nil {
		return tunnel.Status{}, err
	}
	if t.ManagePort > 0 {
		return tunnel.Status{}, errors.New("a management tunnel is tested by its node's status, not by a request through it")
	}
	if t.Engine == model.TunnelEngineRakhsh {
		return s.rakhshStatus(t), nil
	}
	if _, ok := forwarder.ByID(t.Engine); ok {
		return s.forwarderStatus(t), nil
	}
	if t.Mode == model.TunnelModeDirect {
		return s.directStatus(t), nil
	}
	if t.Engine == model.TunnelEngineBackpack {
		return s.backpackStatus(t), nil
	}
	return tunnel.Status{}, fmt.Errorf("tunnel engine %q is not supported", t.Engine)
}

// SpeedtestDial returns a dialer whose connections leave at the exit end of an entry tunnel.
func (s *TunnelService) SpeedtestDial(id int) (func(ctx context.Context, network, addr string) (net.Conn, error), error) {
	t, err := s.get(id)
	if err != nil {
		return nil, err
	}
	switch {
	case t.ManagePort > 0:
		return nil, errors.New("a management tunnel carries a node's panel, not traffic to test")
	case t.Role != model.TunnelRolePortal:
		return nil, errors.New("this is the exit end of a tunnel; run the speed test on the entry end")
	case !t.Enable:
		return nil, errors.New("the tunnel is disabled")
	case t.RelayPort == 0:
		return nil, errors.New("this tunnel has no relay to test through: it carries forwarded ports only. A tunnel made before Dalan 0.8.0 gets one when its setup link is imported again on the other server")
	}
	return tunnelroute.RelayDial(*t), nil
}

// SpeedtestLink returns the dialer of an entry tunnel and the address its exit end answers a speed test at,
// as seen from the exit server.
func (s *TunnelService) SpeedtestLink(id int) (func(ctx context.Context, network, addr string) (net.Conn, error), string, error) {
	dial, err := s.SpeedtestDial(id)
	if err != nil {
		return nil, "", err
	}
	t, err := s.get(id)
	if err != nil {
		return nil, "", err
	}
	return dial, net.JoinHostPort("127.0.0.1", strconv.Itoa(backpack.ThroughputPort(t.RelayPort))), nil
}

// exitSpeedtestAddrs lists where this server answers speed tests: one loopback port for every enabled exit end.
func exitSpeedtestAddrs(tunnels []model.ServerTunnel) []string {
	var addrs []string
	for _, t := range tunnels {
		if t.Role == model.TunnelRoleBridge && t.Enable && t.ParentId == 0 && t.RelayPort > 0 {
			addrs = append(addrs, net.JoinHostPort("127.0.0.1", strconv.Itoa(backpack.ThroughputPort(t.RelayPort))))
		}
	}
	return addrs
}

// speedtestResponders answers the speed tests that entry ends run through this server's exit tunnels.
var speedtestResponders speedtest.Responders

// relayDoors answer the relay on the tunnel interfaces of this server's exit tunnels.
var relayDoors carrier.Doors

// applyChange lets every engine pick up a stored change; a missing engine binary is reported by Status.
func (s *TunnelService) applyChange() {
	s.xrayService.SetToNeedRestart()
	if err := s.ReconcileEngines(); err != nil {
		logger.Warning("tunnel engines:", err)
	}
}

// ReconcileEngines starts and stops the engine processes to match the stored tunnels. Both are
// reconciled even when one fails, and the first error is returned.
func (s *TunnelService) ReconcileEngines() error {
	tunnels, err := s.GetAll()
	if err != nil {
		return err
	}
	tunnels = engine.WithManagement(tunnels)
	var firstErr error
	for _, kind := range allExternalEngines() {
		if err := kind.supervisor().Reconcile(tunnels); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if err := relayDoors.Sync(tunnelroute.Doors(tunnels)); err != nil {
		logger.Warning("tunnels:", err)
	}
	if err := speedtestResponders.Sync(exitSpeedtestAddrs(tunnels)); err != nil {
		logger.Warning("tunnel speed test:", err)
	}
	return firstErr
}

// StopEngines stops every engine process this panel started, those of a connection test included.
func (s *TunnelService) StopEngines() {
	NewLinkTestService().Close()
	for _, kind := range allExternalEngines() {
		kind.supervisor().StopAll()
	}
	_ = speedtestResponders.Sync(nil)
	_ = relayDoors.Sync(nil)
}

// EngineInfo reports on one engine; an empty id means BackPack.
func (s *TunnelService) EngineInfo(id string) (EngineInfo, error) {
	kind, err := externalEngineFor(id)
	if err != nil {
		return EngineInfo{}, err
	}
	sup := kind.supervisor()
	_, statErr := os.Stat(sup.Binary)
	info := EngineInfo{Engine: kind.id, Installed: statErr == nil, Version: kind.installed(sup.Binary), Pinned: kind.pinned}
	tunnels, err := s.GetAll()
	if err != nil {
		return EngineInfo{}, err
	}
	for _, t := range engine.WithManagement(tunnels) {
		if !t.Enable || sup.Wants == nil || !sup.Wants(t) {
			continue
		}
		info.Tunnels++
		if sup.Running(t.FileName()) {
			info.Running++
		}
	}
	return info, nil
}

// InstallEngine downloads the pinned release of one engine through route and starts its tunnels.
func (s *TunnelService) InstallEngine(id string, route EngineRoute) error {
	return s.InstallEngineVersion(id, "", route)
}

// InstallEngineVersion is InstallEngine for a release the user picked; an empty version means the pinned one.
func (s *TunnelService) InstallEngineVersion(id, version string, route EngineRoute) error {
	kind, err := externalEngineFor(id)
	if err != nil {
		return err
	}
	if version == "" {
		version = kind.pinned
	}
	if err := checkEngineVersion(kind, version); err != nil {
		return err
	}
	src, release, err := engineSourceFor(route)
	if err != nil {
		return err
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), engineInstallTimeout)
	defer cancel()
	return s.updateEngineFrom(ctx, kind, src, version)
}

// directInterfaceUp is replaced by tests; the engine creates the interface once the link is established.
var directInterfaceUp = func(name string) bool {
	iface, err := net.InterfaceByName(name)
	return err == nil && iface.Flags&net.FlagUp != 0
}

// directStatus judges a direct tunnel by its link interface, since it has no forwarded Xray traffic to probe.
func (s *TunnelService) directStatus(t *model.ServerTunnel) tunnel.Status {
	if info, _ := s.EngineInfo(model.TunnelEngineBackpack); !info.Installed {
		return tunnel.Status{Error: backpack.ErrNotInstalled.Error()}
	}
	name := backpack.DirectInterface(*t)
	if !directInterfaceUp(name) {
		return tunnel.Status{Error: fmt.Sprintf("the link interface %s is not up", name)}
	}
	status := tunnel.Status{Connected: true}
	if t.Role != model.TunnelRolePortal {
		return status
	}
	status.ExitIP = t.Address
	if backpack.EntryListens(*t) {
		status.ExitIP = ""
	}
	if t.RelayPort > 0 {
		dial, _ := tunnelroute.RelayEndpoints(*t)
		rtt, ok := forwarder.RelayRTT(dial, forwarderStatusTimeout)
		if !ok {
			return tunnel.Status{Error: forwarder.AnswerHint}
		}
		status.LatencyMs = max(rtt.Milliseconds(), 1)
	}
	return status
}

func (s *TunnelService) backpackStatus(t *model.ServerTunnel) tunnel.Status {
	if info, _ := s.EngineInfo(model.TunnelEngineBackpack); !info.Installed {
		return tunnel.Status{Error: backpack.ErrNotInstalled.Error()}
	}
	if !tunnelEngines.Running(t.FileName()) {
		if err := backpack.HelperInstaller.Ensure(*t); err != nil {
			return tunnel.Status{Error: err.Error()}
		}
		return tunnel.Status{Error: "BackPack is not running this tunnel"} // the last report of its engine is old
	}
	snap, err := backpack.ReadSnapshot(tunnelEngines.Dir, t.FileName())
	if err != nil {
		return tunnel.Status{Error: err.Error()}
	}
	status := tunnel.Status{Connected: snap.Connected}
	// On the entry end the connected peer is the exit server, which is where traffic leaves.
	if t.Role == model.TunnelRolePortal && snap.Connected {
		if host, _, err := net.SplitHostPort(snap.Peer); err == nil {
			status.ExitIP = host
		}
	}
	return status
}

// forwarderStatus judges a tunnel on a forwarding engine by its process and, on the entry end, by an answer
// that comes back from the exit through the relay.
func (s *TunnelService) forwarderStatus(t *model.ServerTunnel) tunnel.Status {
	kind, err := externalEngineFor(t.Engine)
	if err != nil {
		return tunnel.Status{Error: err.Error()}
	}
	sup := kind.supervisor()
	if _, err := os.Stat(sup.Binary); err != nil {
		return tunnel.Status{Error: sup.NotInstalled.Error()}
	}
	if !sup.Running(t.FileName()) {
		return tunnel.Status{Error: kind.label + " is not running this tunnel"}
	}
	if t.Engine == model.TunnelEngineDNS {
		return dnsTunnelStatus(t, sup)
	}
	var ways *dalan.DalanStatus
	if t.Engine == model.TunnelEngineDalan {
		if ways, err = dalan.ReadStatus(forwarder.DalanStatusFile(sup.Dir, t.FileName())); err != nil {
			return tunnel.Status{Error: err.Error()}
		}
		if ways.Problem != "" && (ways.Sending == "" || ways.Receiving == "") {
			return tunnel.Status{Error: ways.Problem, Dalan: ways}
		}
		if ways.Sending == "" && ways.Receiving == "" {
			return tunnel.Status{Error: "no way to the other server is open: HTTPS, UDP and ping all wait for an answer", Dalan: ways}
		}
	}
	rtt, ok := forwarder.Check(*t, sup.Running, forwarderStatusTimeout)
	if !ok {
		return tunnel.Status{Error: forwarder.AnswerHint, Dalan: ways}
	}
	status := tunnel.Status{Connected: true, Dalan: ways}
	if rtt > 0 {
		status.LatencyMs = max(rtt.Milliseconds(), 1)
	}
	if t.Role == model.TunnelRolePortal && t.Mode == model.TunnelModeDirect {
		status.ExitIP = t.Address
	}
	return status
}

// rakhshStatus judges a Rakhsh tunnel by the lanes its process reports; the entry end shows how many are up.
func (s *TunnelService) rakhshStatus(t *model.ServerTunnel) tunnel.Status {
	ctx, cancel := context.WithTimeout(context.Background(), rakhshStatusTimeout)
	defer cancel()
	st, err := rakhsh.ReadStatus(ctx, rakhshEngines.Binary, rakhsh.ControlSocket(rakhshEngines.Dir, t.FileName()))
	if err != nil {
		return tunnel.Status{Error: err.Error()}
	}
	status := tunnel.Status{Connected: st.Connected, LanesUp: st.LanesUp, TargetLanes: st.TargetLanes, LossPct: st.LossPct}
	if st.RTTMs != nil {
		status.LatencyMs = int64(*st.RTTMs + 0.5)
	}
	if !st.Connected {
		status.Error = fmt.Sprintf("no lane is up (0 of %d)", st.TargetLanes)
	}
	if t.Mode == model.TunnelModeDirect && t.Role == model.TunnelRolePortal {
		status.ExitIP = t.Address
	}
	return status
}
