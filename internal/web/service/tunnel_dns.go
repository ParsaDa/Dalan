package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/portcheck"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dnstunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/engine"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/tunnelroute"
)

// checkDNSPort is replaced by tests, which may not open port 53.
var checkDNSPort = dnstunnel.CheckPort

// firstSocksPort is where the search for a port of the SOCKS door begins.
const firstSocksPort = 10853

// DNSTunnel is one Master DNS tunnel as its page shows it.
type DNSTunnel struct {
	Id      int    `json:"id" example:"7"`
	Name    string `json:"name" example:"dns-frankfurt"`
	Enable  bool   `json:"enable" example:"true"`
	Entry   bool   `json:"entry" example:"true"`
	Address string `json:"address" example:"203.0.113.7"`
	NodeId  int    `json:"nodeId" example:"3"`
	// Engine is "both", "master" or "vay".
	Engine       string `json:"engine" example:"both"`
	MasterDomain string `json:"masterDomain" example:"m.example.com"`
	VayDomain    string `json:"vayDomain" example:"v.example.com"`
	// Outbound is the tag that rules and balancers can use.
	Outbound string            `json:"outbound" example:"tunnel-dns-frankfurt"`
	Settings model.DNSSettings `json:"settings"`
	// SocksUser and SocksPass open the SOCKS door; they are empty at the exit end.
	SocksUser string       `json:"socksUser" example:"dalan"`
	SocksPass string       `json:"socksPass" example:"0f3a5c7e9b1d2f4a6c8e"`
	Inbounds  []DNSInbound `json:"inbounds"`
	// Records are what its domains need at their DNS provider.
	Records []DNSRecord `json:"records"`
	// Status is what the engine reports; Problem says why there is no report.
	Status  *dnstunnel.DNSStatus `json:"status,omitempty"`
	Problem string               `json:"problem" example:""`
	// Up and Down are all bytes that went through its outbound.
	Up   int64 `json:"up" example:"1048576"`
	Down int64 `json:"down" example:"5242880"`
}

// DNSInbound is a local inbound and how it stands to a DNS tunnel.
type DNSInbound struct {
	Tag    string `json:"tag" example:"in-443-tcp"`
	Remark string `json:"remark" example:"VLESS-443"`
	Port   int    `json:"port" example:"443"`
	On     bool   `json:"on" example:"true"`
	// Usual is the tunnel it leaves through otherwise, empty when it has none.
	Usual string `json:"usual" example:"de1"`
	// Active says that its traffic goes over DNS now.
	Active bool `json:"active" example:"true"`
}

// DNSEdit is what the entry end can change by itself, also while the server abroad cannot be reached.
type DNSEdit struct {
	Engine   string            `json:"engine" example:"both"`
	Inbounds []string          `json:"inbounds"`
	Settings model.DNSSettings `json:"settings"`
}

func dnsTunnels(tunnels []model.ServerTunnel) []model.ServerTunnel {
	return slices.DeleteFunc(slices.Clone(tunnels), func(t model.ServerTunnel) bool { return t.Engine != model.TunnelEngineDNS })
}

func (s *TunnelService) getDNS(id int) (*model.ServerTunnel, error) {
	t, err := s.get(id)
	if err == nil && t.Engine != model.TunnelEngineDNS {
		return nil, fmt.Errorf("tunnel %q is not a Master DNS tunnel", t.Name)
	}
	return t, err
}

// DNSTunnels lists the Master DNS tunnels of this server.
func (s *TunnelService) DNSTunnels() ([]DNSTunnel, error) {
	all, err := s.ListWithTraffic()
	if err != nil {
		return nil, err
	}
	var inbounds []model.Inbound
	if err := database.GetDB().Select("tag, remark, port").Where("node_id IS NULL AND enable = ?", true).Order("id asc").Find(&inbounds).Error; err != nil {
		return nil, err
	}
	out := []DNSTunnel{}
	for _, t := range dnsTunnels(all) {
		out = append(out, viewDNS(t, all, inbounds))
	}
	return out, nil
}

func viewDNS(t model.ServerTunnel, all []model.ServerTunnel, inbounds []model.Inbound) DNSTunnel {
	v := DNSTunnel{
		Id: t.Id, Name: t.Name, Enable: t.Enable, Entry: t.Role == model.TunnelRolePortal, Address: t.Address, NodeId: t.NodeId,
		Engine: t.Transport, Settings: t.DNSOrDefault(), Inbounds: []DNSInbound{}, Records: []DNSRecord{}, Up: t.Up, Down: t.Down,
	}
	v.MasterDomain, _ = t.Options[forwarder.DNSMasterDomain].(string)
	v.VayDomain, _ = t.Options[forwarder.DNSVayDomain].(string)
	v.Settings.Resolvers, v.Settings.Scanned = append([]string{}, v.Settings.Resolvers...), append([]string{}, v.Settings.Scanned...)
	if records, err := dnsRecordsOf(t); err == nil {
		v.Records = records
	}
	if t.Enable {
		st, err := dnstunnel.ReadStatus(dnsStatusFile(t))
		if err != nil {
			v.Problem = err.Error()
		} else {
			v.Status, v.Problem = st, st.Problem
		}
	}
	if !v.Entry {
		return v
	}
	v.Outbound = tunnelroute.PortalOutboundTag(t.Name)
	v.SocksUser, v.SocksPass = tunnelroute.DNSSocksAccount(t)
	carried := dnsStandIns.of(t.Id)
	for _, in := range inbounds {
		row := DNSInbound{Tag: in.Tag, Remark: in.Remark, Port: in.Port, On: slices.Contains(t.RouteInbounds, in.Tag)}
		if u := usualTunnel(all, in.Tag); u != nil {
			row.Usual = u.Name
		}
		row.Active = row.On && t.Enable && (v.Settings.When != model.DNSWhenDown || slices.Contains(carried, in.Tag))
		v.Inbounds = append(v.Inbounds, row)
	}
	return v
}

func dnsStatusFile(t model.ServerTunnel) string {
	return forwarder.DalanStatusFile(forwarderEngines[model.TunnelEngineDNS].Dir, t.FileName())
}

// usualTunnel is the tunnel that an inbound leaves through while no DNS tunnel has it.
func usualTunnel(tunnels []model.ServerTunnel, tag string) *model.ServerTunnel {
	for i, t := range tunnels {
		if t.Engine != model.TunnelEngineDNS && tunnelroute.Routable(t) && slices.Contains(t.RouteInbounds, tag) {
			return &tunnels[i]
		}
	}
	return nil
}

// EditDNS changes what the entry end keeps to itself, so it works without the server abroad.
func (s *TunnelService) EditDNS(id int, edit DNSEdit) (*model.ServerTunnel, error) {
	t, err := s.getDNS(id)
	if err != nil {
		return nil, err
	}
	if t.Role != model.TunnelRolePortal {
		return nil, errors.New("this is the server abroad; change the tunnel on the server that users connect to")
	}
	next := *t
	settings := edit.Settings
	if err := s.checkDNSSettings(t, &settings); err != nil {
		return nil, err
	}
	next.DNS, next.RouteInbounds = &settings, edit.Inbounds
	if edit.Engine != "" {
		next.Transport = edit.Engine
	}
	if err := forwarder.Validate(next); err != nil {
		return nil, err
	}
	if err := s.commitEdit(t, &next); err != nil {
		return nil, err
	}
	return &next, nil
}

func (s *TunnelService) checkDNSSettings(old *model.ServerTunnel, d *model.DNSSettings) error {
	switch d.When {
	case "":
		d.When = model.DNSWhenAlways
	case model.DNSWhenAlways, model.DNSWhenDown:
	default:
		return fmt.Errorf("when has to be %q or %q", model.DNSWhenAlways, model.DNSWhenDown)
	}
	for _, list := range []*[]string{&d.Resolvers, &d.Scanned} {
		own := []string{}
		for _, r := range *list {
			addr, err := dnstunnel.CleanResolver(r)
			if err != nil {
				return err
			}
			if !slices.Contains(own, addr) {
				own = append(own, addr)
			}
		}
		*list = own
	}
	if d.OnlyOwn && len(d.Resolvers)+len(d.Scanned) == 0 {
		return errors.New("add a resolver of your own before you leave the built-in list out")
	}
	if !d.Socks {
		return nil
	}
	before := old.DNSOrDefault()
	if d.SocksPort == 0 {
		port, err := s.freeSocksPort(old.Id)
		if err != nil {
			return err
		}
		d.SocksPort = port
		return nil
	}
	if d.SocksPort < 1 || d.SocksPort > 65535 {
		return fmt.Errorf("SOCKS port %d is out of range", d.SocksPort)
	}
	if before.Socks && before.SocksPort == d.SocksPort {
		return nil
	}
	return s.socksPortFree(d.SocksPort, old.Id)
}

func (s *TunnelService) freeSocksPort(except int) (int, error) {
	for port := firstSocksPort; port < firstSocksPort+200; port++ {
		if s.socksPortFree(port, except) == nil {
			return port, nil
		}
	}
	return 0, errors.New("no free port for the SOCKS door was found; type one")
}

func (s *TunnelService) socksPortFree(port, except int) error {
	if owner := PortOwner(port); owner != "" {
		return fmt.Errorf("port %d is already used on this server by %s", port, owner)
	}
	tunnels, err := s.GetAll()
	if err != nil {
		return err
	}
	for _, t := range dnsTunnels(tunnels) {
		if own := t.DNSOrDefault(); t.Id != except && own.Socks && own.SocksPort == port {
			return fmt.Errorf("port %d is already used on this server by the tunnel %q", port, t.Name)
		}
	}
	if held := portcheck.Held(portcheck.NetworkTCP, port); held != nil {
		return held
	}
	return nil
}

// dnsTunnelStatus reads what the process says, and takes the same words for the Tunnels page.
func dnsTunnelStatus(t *model.ServerTunnel, sup *engine.Supervisor) tunnel.Status {
	st, err := dnstunnel.ReadStatus(forwarder.DalanStatusFile(sup.Dir, t.FileName()))
	if err != nil {
		return tunnel.Status{Error: err.Error()}
	}
	if st.Problem != "" {
		return tunnel.Status{Error: st.Problem}
	}
	if t.Role != model.TunnelRolePortal {
		return tunnel.Status{Connected: true}
	}
	if !st.Works() {
		return tunnel.Status{Error: dnsWaits(st)}
	}
	status := tunnel.Status{Connected: true, ExitIP: t.Address}
	for _, e := range st.Engines {
		if e.Up && (status.LatencyMs == 0 || e.DelayMs < status.LatencyMs) {
			status.LatencyMs = max(e.DelayMs, 1)
		}
	}
	return status
}

func dnsWaits(st *dnstunnel.DNSStatus) string {
	answers := slices.ContainsFunc(st.Resolvers, func(r dnstunnel.DNSResolver) bool { return r.State != dnstunnel.StateResting })
	switch {
	case answers:
		return "resolvers answer, but neither engine has connected yet"
	case st.Searched < st.SearchTotal:
		return fmt.Sprintf("looking for resolvers that reach the server abroad: %d of %d tried", st.Searched, st.SearchTotal)
	}
	return "no resolver reaches the server abroad. Check the records of the domain and that UDP port 53 is open there"
}

// dnsStandInTable remembers which inbounds each DNS tunnel has taken over from a tunnel that is down.
type dnsStandInTable struct {
	mu     sync.Mutex
	health map[int]health
	taken  map[int][]string
}

var dnsStandIns = &dnsStandInTable{}

func (d *dnsStandInTable) of(id int) []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.taken[id]
}

// over marks the DNS tunnels with the inbounds they carry now, for the Xray config.
func (d *dnsStandInTable) over(tunnels []model.ServerTunnel) []model.ServerTunnel {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.taken) == 0 {
		return tunnels
	}
	out := slices.Clone(tunnels)
	for i := range out {
		out[i].Carrying = d.taken[out[i].Id]
	}
	return out
}

// record decides anew which inbounds go over DNS, and says whether anything changed.
func (d *dnsStandInTable) record(tunnels []model.ServerTunnel, up map[int]bool, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	next := map[int]health{}
	for id, isUp := range up {
		h, known := d.health[id]
		if !known || h.up != isUp {
			h = health{isUp, now}
		}
		next[id] = h
	}
	taken := map[int][]string{}
	for _, t := range tunnels {
		if t.Engine != model.TunnelEngineDNS || !tunnelroute.Routable(t) || t.DNSOrDefault().When != model.DNSWhenDown {
			continue
		}
		for _, tag := range t.RouteInbounds {
			usual := usualTunnel(tunnels, tag)
			if usual == nil {
				continue
			}
			h, settled := next[usual.Id], now.Sub(next[usual.Id].since)
			had := slices.Contains(d.taken[t.Id], tag)
			if had && h.up && settled < standBackAfter || !h.up && (had || settled >= standInAfter && next[t.Id].up) {
				taken[t.Id] = append(taken[t.Id], tag)
			}
		}
	}
	changed := fmt.Sprint(taken) != fmt.Sprint(d.taken)
	d.health, d.taken = next, taken
	return changed
}

// followDNS moves inbounds between their usual tunnel and DNS; standsIn are the tunnels a backup carries.
func (s *TunnelService) followDNS(tunnels []model.ServerTunnel, now time.Time) bool {
	up := map[int]bool{}
	for _, t := range tunnels {
		if !tunnelroute.Routable(t) {
			continue
		}
		up[t.Id] = tunnelUp(t) || standIns.of(t.Id) != 0
	}
	if !dnsStandIns.record(tunnels, up, now) {
		return false
	}
	for _, t := range dnsTunnels(tunnels) {
		if tags := dnsStandIns.of(t.Id); len(tags) > 0 {
			logger.Infof("tunnel %s: carries %s while the usual tunnel is down", t.Name, strings.Join(tags, ", "))
		}
	}
	return true
}

// tunnelUp says whether a tunnel of any engine carries traffic now, by the fastest sign its engine gives.
func tunnelUp(t model.ServerTunnel) bool {
	switch t.Engine {
	case model.TunnelEngineDalan:
		return dalanUp(t)
	case model.TunnelEngineDNS:
		st, err := dnstunnel.ReadStatus(dnsStatusFile(t))
		return err == nil && st.Works()
	}
	check := tunnelWatch.Get(t.Id)
	return check == nil || !check.Down
}

// exitIP makes sure that the server abroad is given by an address that a name server record can lead to.
func exitIP(address string) (net.IP, error) {
	ip := net.ParseIP(strings.Trim(strings.TrimSpace(address), "[]"))
	if ip == nil {
		return nil, fmt.Errorf("%q is not an IP address: a DNS tunnel needs the public IP of the server abroad", address)
	}
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return nil, fmt.Errorf("%s is not a public address, so resolvers cannot reach it", ip)
	}
	return ip, nil
}

var errSetupRuns = errors.New("a setup is already running")

func waitContext(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
