package service

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/portcheck"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/rakhsh"
)

// Why the last test of a direct download failed.
const (
	directProblemPort      = "port"
	directProblemTLS       = "tls"
	directProblemTunnel    = "tunnel"
	directProblemTunnelTLS = "tunnelTls"
	directProblemClients   = "clients"
)

// directCheckWait stays under the 30 seconds a panel request may take; the card asks again while the node syncs.
var (
	directCheckWait  = 15 * time.Second
	directCheckEvery = 2 * time.Second
	directDialWait   = 6 * time.Second
)

// directPorts are tried in order for a new inbound: usual HTTPS ports that are rarely taken by a panel.
var directPorts = []int{2087, 2096, 2083, 2053, 8443, 2443, 3443, 4443, 9443}

// directMu keeps one change of a tunnel's direct download from working on what another is replacing.
var directMu sync.Mutex

// DirectInput is what the owner types on the tunnel card; Values left out keeps those of the inbound.
type DirectInput struct {
	Remark  string        `json:"remark" example:"Frankfurt direct"`
	Port    int           `json:"port" example:"2087"`
	Clients string        `json:"clients" example:"all"`
	Group   string        `json:"group" example:""`
	TotalGB float64       `json:"totalGB" example:"0"`
	Days    int           `json:"days" example:"0"`
	Values  *DirectValues `json:"values"`
}

type DirectGroup struct {
	Name    string `json:"name" example:"VIP"`
	Clients int    `json:"clients" example:"8"`
}

// DirectForm is what the tunnel card shows when its direct download fields open.
type DirectForm struct {
	On              bool          `json:"on" example:"false"`
	Remark          string        `json:"remark" example:"Frankfurt direct"`
	Port            int           `json:"port" example:"2087"`
	Clients         string        `json:"clients" example:"all"`
	Group           string        `json:"group" example:""`
	TotalGB         float64       `json:"totalGB" example:"0"`
	Days            int           `json:"days" example:"0"`
	DownloadAddress string        `json:"downloadAddress" example:"203.0.113.20"`
	AllClients      int           `json:"allClients" example:"25"`
	Groups          []DirectGroup `json:"groups"`
	Values          DirectValues  `json:"values"`
}

func directForward(port int) string {
	return fmt.Sprintf("%d=127.0.0.1:%d", port, port)
}

func withDirectForward(ports []string, old, next *model.DirectDownload) []string {
	out := slices.Clone(ports)
	if old != nil {
		out = slices.DeleteFunc(out, func(p string) bool { return p == directForward(old.Port) })
	}
	if next != nil {
		out = append(out, directForward(next.Port))
	}
	return out
}

// directBlocked says why a tunnel cannot serve direct download, or nil when it can.
func directBlocked(t *model.ServerTunnel) error {
	switch {
	case t.Role != model.TunnelRolePortal || t.ManagePort > 0 || t.ParentId > 0:
		return errors.New("direct download is set up on the entry end of an ordinary tunnel")
	case t.NodeId == 0:
		return errors.New("direct download needs a tunnel whose two ends were made from this panel")
	case t.Engine == model.TunnelEngineRakhsh && rakhsh.IsDatagram(t.Transport):
		return errors.New("a shabdiz tunnel carries one UDP port and cannot carry the uploads")
	case forwarder.SendsRealClientIP(*t), t.Engine == model.TunnelEngineBackpack && t.Options["proxy_protocol"] == true:
		return errors.New("this tunnel sends a PROXY header with each connection, which direct downloads do not have; turn that setting off first")
	}
	return nil
}

func (s *TunnelService) directTunnel(id int) (*model.ServerTunnel, *model.Node, error) {
	t, err := s.get(id)
	if err != nil {
		return nil, nil, err
	}
	if err := directBlocked(t); err != nil {
		return nil, nil, err
	}
	node, err := (&NodeService{}).GetById(t.NodeId)
	if err != nil || node == nil {
		return nil, nil, fmt.Errorf("node %d does not exist", t.NodeId)
	}
	return t, node, nil
}

func directIsOn(t *model.ServerTunnel) bool { return t.Direct != nil && t.Direct.InboundId > 0 }

// DirectForm returns the fields of a tunnel's direct download: the stored ones, or fresh ones when it is off.
func (s *TunnelService) DirectForm(id int, fresh bool) (*DirectForm, error) {
	t, node, err := s.directTunnel(id)
	if err != nil {
		return nil, err
	}
	form := &DirectForm{Clients: model.DirectClientsAll, DownloadAddress: node.ShareAddress(), Groups: []DirectGroup{}}
	var total int64
	if err := database.GetDB().Model(&model.ClientRecord{}).Count(&total).Error; err != nil {
		return nil, err
	}
	form.AllClients = int(total)
	groups, err := (&ClientService{}).ListGroups()
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		form.Groups = append(form.Groups, DirectGroup{Name: g.Name, Clients: g.ClientCount})
	}
	if directIsOn(t) {
		ib, err := (&InboundService{}).GetInbound(t.Direct.InboundId)
		if err != nil {
			return nil, err
		}
		d := t.Direct
		form.On, form.Remark, form.Port = true, ib.Remark, d.Port
		form.Clients, form.Group, form.Days = d.Clients, d.Group, d.Days
		form.TotalGB = float64(ib.Total) / (1 << 30)
		form.Values = directValuesOf(ib.StreamSettings)
	} else {
		form.Port = s.freeDirectPort(t)
	}
	if fresh || !form.On {
		if form.Values, err = newDirectValues(); err != nil {
			return nil, err
		}
	}
	return form, nil
}

func (s *TunnelService) freeDirectPort(t *model.ServerTunnel) int {
	for _, port := range directPorts {
		var used int64
		err := database.GetDB().Model(&model.Inbound{}).Where("node_id = ? AND port = ?", t.NodeId, port).Count(&used).Error
		if err == nil && used == 0 && s.directPortFree(port) == nil {
			return port
		}
	}
	return 0
}

// directPortFree says whether a tunnel can start listening on a port of this server.
func (s *TunnelService) directPortFree(port int) error {
	owner := PortOwner(port)
	if owner == "" {
		tunnels, err := s.GetAll()
		if err != nil {
			return err
		}
		for _, t := range tunnels {
			if t.RelayPort == port || slices.ContainsFunc(t.ForwardPorts, func(p string) bool { return listensOn(p, port) }) {
				owner = fmt.Sprintf("the tunnel %q", t.Name)
			}
		}
	}
	if owner != "" {
		return fmt.Errorf("port %d is already used on this server by %s", port, owner)
	}
	if held := portcheck.Held(portcheck.NetworkTCP, port); held != nil {
		return held
	}
	return nil
}

// listensOn reads the listening side of a forward: "443", "443=…", "0.0.0.0:443=…" or a range "400-450=…".
func listensOn(forward string, port int) bool {
	listen, target, _ := strings.Cut(forward, "=")
	if strings.HasSuffix(target, "/udp") {
		return false
	}
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		listen = listen[i+1:]
	}
	from, to, isRange := strings.Cut(listen, "-")
	first, err := strconv.Atoi(from)
	if err != nil {
		return false
	}
	last := first
	if isRange {
		if last, err = strconv.Atoi(to); err != nil {
			return false
		}
	}
	return port >= first && port <= last
}

func (in DirectInput) checked() (DirectInput, error) {
	in.Remark, in.Group = strings.TrimSpace(in.Remark), strings.TrimSpace(in.Group)
	switch {
	case in.Remark == "":
		return in, errors.New("write a remark")
	case in.Port < 1 || in.Port > 65535:
		return in, errors.New("the port must be between 1 and 65535")
	case in.TotalGB < 0 || in.Days < 0 || in.TotalGB > 1<<30 || in.Days > 36500:
		return in, errors.New("total flow and duration must be zero or more")
	}
	switch in.Clients {
	case model.DirectClientsAll, model.DirectClientsNone:
		in.Group = ""
	case model.DirectClientsGroup:
		if in.Group == "" {
			return in, errors.New("choose a client group")
		}
	default:
		return in, errors.New("clients must be all, group or none")
	}
	return in, nil
}

// SaveDirect turns direct download on or changes it: the inbound on the node first, then the port that brings
// uploads to it. Nobody gets the config before CheckDirect has seen the port answer.
func (s *TunnelService) SaveDirect(id, userID int, in DirectInput) (*model.DirectDownload, error) {
	in, err := in.checked()
	if err != nil {
		return nil, err
	}
	directMu.Lock()
	defer directMu.Unlock()
	t, node, err := s.directTunnel(id)
	if err != nil {
		return nil, err
	}
	if t.Direct == nil || t.Direct.Port != in.Port {
		if err := s.directPortFree(in.Port); err != nil {
			return nil, err
		}
	}
	if in.Values != nil {
		values, err := in.Values.checked()
		if err != nil {
			return nil, err
		}
		in.Values = &values
	}
	next := &model.DirectDownload{Port: in.Port, Clients: in.Clients, Group: in.Group, Days: in.Days}
	if directIsOn(t) {
		return next, s.changeDirect(t, node, next, in)
	}
	return next, s.createDirect(t, node, next, userID, in)
}

// directShareAddress is where users upload to: this server's saved address, or the one its node dials.
func directShareAddress(t *model.ServerTunnel) (string, error) {
	saved, err := (&SettingService{}).GetServerAddress()
	if err != nil {
		return "", err
	}
	if saved = strings.TrimSpace(saved); saved != "" {
		return saved, nil
	}
	if t.Mode == model.TunnelModeDirect {
		return "", errors.New("save this server's address in Settings first; users upload to it")
	}
	return t.Address, nil
}

func directExpiry(days int) int64 {
	if days == 0 {
		return 0
	}
	return time.Now().Add(time.Duration(days) * 24 * time.Hour).UnixMilli()
}

func (s *TunnelService) createDirect(t *model.ServerTunnel, node *model.Node, next *model.DirectDownload, userID int, in DirectInput) error {
	if in.Values == nil {
		fresh, err := newDirectValues()
		if err != nil {
			return err
		}
		in.Values = &fresh
	}
	share, err := directShareAddress(t)
	if err != nil {
		return err
	}
	stream, err := directStream(*in.Values, node.ShareAddress(), in.Port)
	if err != nil {
		return err
	}
	inbounds := &InboundService{}
	ib, restart, err := inbounds.AddInbound(&model.Inbound{
		UserId: userID, Remark: in.Remark, Enable: true, Port: in.Port, Protocol: model.VLESS, NodeID: &node.Id,
		Settings:       `{"clients": [], "decryption": "none", "encryption": "none"}`,
		StreamSettings: stream, Sniffing: `{"enabled": false}`,
		Total: int64(in.TotalGB * (1 << 30)), ExpiryTime: directExpiry(in.Days),
		ShareAddrStrategy: "custom", ShareAddr: share, DisableFlow: true,
	})
	if err != nil {
		return err
	}
	if restart {
		s.xrayService.SetToNeedRestart()
	}
	next.InboundId = ib.Id
	if err := s.storeDirect(t, next); err != nil {
		if _, delErr := inbounds.DelInbound(ib.Id); delErr != nil {
			logger.Warning("direct download: removing the inbound of a tunnel that did not take its port:", delErr)
		}
		return err
	}
	return nil
}

func (s *TunnelService) changeDirect(t *model.ServerTunnel, node *model.Node, next *model.DirectDownload, in DirectInput) error {
	old := *t.Direct
	inbounds := &InboundService{}
	ib, err := inbounds.GetInbound(old.InboundId)
	if err != nil {
		return err
	}
	ib.Remark, ib.Port, ib.Total = in.Remark, in.Port, int64(in.TotalGB*(1<<30))
	if in.Days != old.Days {
		ib.ExpiryTime = directExpiry(in.Days)
	}
	if in.Values != nil {
		if ib.StreamSettings, err = directStream(*in.Values, node.ShareAddress(), in.Port); err != nil {
			return err
		}
	}
	next.InboundId, next.Ready, next.Problem = old.InboundId, old.Ready, old.Problem
	sameClients := old.Clients == next.Clients && old.Group == next.Group
	if err := s.storeDirect(t, next); err != nil {
		return err
	}
	_, restart, err := inbounds.UpdateInbound(ib)
	if err != nil {
		changed := *t
		changed.Direct, changed.ForwardPorts = next, withDirectForward(t.ForwardPorts, &old, next)
		if undoErr := s.storeDirect(&changed, &old); undoErr != nil {
			logger.Warning("direct download: putting back the port of tunnel", t.Name, "failed:", undoErr)
		}
		return err
	}
	if restart {
		s.xrayService.SetToNeedRestart()
	}
	if next.Ready && !sameClients {
		return s.giveDirect(next)
	}
	return nil
}

// storeDirect saves a tunnel's direct download with its forwarded port. The engines and the node are only
// touched when the port changes, because that makes the tunnel connect again.
func (s *TunnelService) storeDirect(t *model.ServerTunnel, next *model.DirectDownload) error {
	if t.Direct != nil && next != nil && t.Direct.Port == next.Port {
		return saveDirectState(t.Id, next)
	}
	changed := *t
	changed.Options = maps.Clone(t.Options)
	changed.ForwardPorts = withDirectForward(t.ForwardPorts, t.Direct, next)
	changed.Direct = next
	return s.commitEdit(t, &changed)
}

func saveDirectState(tunnelID int, d *model.DirectDownload) error {
	return database.GetDB().Model(&model.ServerTunnel{Id: tunnelID}).Select("direct").Updates(&model.ServerTunnel{Direct: d}).Error
}

// CheckDirect tests a direct download as a user's app would reach it, both ways, and hands it to the chosen
// clients once both answer. It tries again for a while, since the node takes the inbound on its next sync.
func (s *TunnelService) CheckDirect(ctx context.Context, id int) (*model.DirectDownload, error) {
	t, node, err := s.directTunnel(id)
	if err != nil {
		return nil, err
	}
	if !directIsOn(t) {
		return nil, errors.New("direct download is off on this tunnel")
	}
	ib, err := (&InboundService{}).GetInbound(t.Direct.InboundId)
	if err != nil {
		return nil, err
	}
	name := directValuesOf(ib.StreamSettings).ServerName
	problem := directProblem(ctx, strings.Trim(node.ShareAddress(), "[]"), t.Direct.Port, name)

	directMu.Lock()
	defer directMu.Unlock()
	now, err := s.get(id)
	if err != nil {
		return nil, err
	}
	if !directIsOn(now) || now.Direct.InboundId != t.Direct.InboundId || now.Direct.Port != t.Direct.Port {
		return nil, errors.New("direct download changed while it was being tested; test it again")
	}
	d := now.Direct
	d.Problem = problem
	if problem == "" && !d.Ready {
		if err := s.giveDirect(d); err != nil {
			logger.Warning("direct download of tunnel", now.Name+":", err)
			d.Problem = directProblemClients
		} else {
			d.Ready = true
		}
	}
	return d, saveDirectState(id, d)
}

func directProblem(ctx context.Context, address string, port int, serverName string) string {
	ctx, cancel := context.WithTimeout(ctx, directCheckWait)
	defer cancel()
	for {
		problem := directProbe(ctx, address, port, serverName, directProblemPort, directProblemTLS)
		if problem == "" {
			problem = directProbe(ctx, "127.0.0.1", port, serverName, directProblemTunnel, directProblemTunnelTLS)
		}
		if problem == "" {
			return ""
		}
		select {
		case <-ctx.Done():
			return problem
		case <-time.After(directCheckEvery):
		}
	}
}

// directProbe finishes a TLS handshake for the REALITY name. The listener passes a stranger on to its target, so
// only a certificate for that name proves the port reached the right inbound.
func directProbe(ctx context.Context, address string, port int, serverName, noAnswer, wrongAnswer string) string {
	ctx, cancel := context.WithTimeout(ctx, directDialWait)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(address, strconv.Itoa(port)))
	if err != nil {
		return noAnswer
	}
	defer conn.Close()
	client := tls.Client(conn, &tls.Config{
		ServerName: serverName, MinVersion: tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // the name is checked below; no data is sent and the clock may be off
		VerifyConnection: func(cs tls.ConnectionState) error {
			return cs.PeerCertificates[0].VerifyHostname(serverName)
		},
	})
	if err := client.HandshakeContext(ctx); err != nil {
		return wrongAnswer
	}
	return ""
}

// giveDirect makes the inbound's clients the chosen ones.
func (s *TunnelService) giveDirect(d *model.DirectDownload) error {
	clients, inbounds := &ClientService{}, &InboundService{}
	var want []string
	var err error
	switch d.Clients {
	case model.DirectClientsAll:
		err = database.GetDB().Model(&model.ClientRecord{}).Order("id").Pluck("email", &want).Error
	case model.DirectClientsGroup:
		want, err = clients.EmailsByGroup(d.Group)
	}
	if err != nil {
		return err
	}
	ib, err := inbounds.GetInbound(d.InboundId)
	if err != nil {
		return err
	}
	current, err := inbounds.GetClients(ib)
	if err != nil {
		return err
	}
	have := clientEmailsFromClients(current)
	missing := func(from, in []string) []string {
		return slices.DeleteFunc(slices.Clone(from), func(e string) bool { return slices.Contains(in, e) })
	}
	target := []int{d.InboundId}
	removed, restartA, err := clients.BulkDetach(inbounds, missing(have, want), target)
	if err != nil {
		return err
	}
	added, restartB, err := clients.BulkAttach(inbounds, missing(want, have), target)
	if err != nil {
		return err
	}
	if restartA || restartB {
		s.xrayService.SetToNeedRestart()
	}
	if failed := append(removed.Errors, added.Errors...); len(failed) > 0 {
		return fmt.Errorf("%d clients could not be changed: %s", len(failed), failed[0])
	}
	return nil
}

// StopDirect deletes the inbound abroad, then takes its port out of the tunnel.
func (s *TunnelService) StopDirect(id int) error {
	t, err := s.get(id)
	if err != nil {
		return err
	}
	if t.Direct == nil {
		return nil
	}
	if t.Direct.InboundId > 0 {
		restart, err := (&InboundService{}).DelInbound(t.Direct.InboundId)
		if err != nil {
			return err
		}
		if restart {
			s.xrayService.SetToNeedRestart()
		}
	}
	s.SweepDirect()
	return nil
}

// SweepDirect takes the port out of every tunnel whose direct inbound is gone. The watch job repeats it, so a node
// that was away gets its end later.
func (s *TunnelService) SweepDirect() {
	directMu.Lock()
	defer directMu.Unlock()
	tunnels, err := s.GetAll()
	if err != nil {
		logger.Warning("direct download:", err)
		return
	}
	for i := range tunnels {
		t := &tunnels[i]
		if t.Direct == nil || t.Direct.InboundId > 0 {
			continue
		}
		if err := s.storeDirect(t, nil); err != nil {
			logger.Warning("direct download: removing the port of tunnel", t.Name, "failed, trying again later:", err)
		}
	}
}

// forgetDirectInbound marks the direct download of a deleted inbound as gone. SQLite hands a freed id out again,
// so the mark is set in the transaction that deletes the row.
func forgetDirectInbound(tx *gorm.DB, inboundID int) error {
	t, err := tunnelOfDirectInbound(tx, inboundID)
	if err != nil || t == nil {
		return err
	}
	t.Direct.InboundId = 0
	return tx.Model(&model.ServerTunnel{Id: t.Id}).Select("direct").Updates(&model.ServerTunnel{Direct: t.Direct}).Error
}

func tunnelOfDirectInbound(tx *gorm.DB, inboundID int) (*model.ServerTunnel, error) {
	tunnels, err := listTunnels(tx)
	if err != nil {
		return nil, err
	}
	for i := range tunnels {
		if d := tunnels[i].Direct; d != nil && d.InboundId == inboundID {
			return &tunnels[i], nil
		}
	}
	return nil, nil
}

// keepDirectLeg makes a saved inbound's download part follow its own path and keys, whoever saves it.
func keepDirectLeg(inbound *model.Inbound) error {
	t, err := tunnelOfDirectInbound(database.GetDB(), inbound.Id)
	if err != nil || t == nil {
		return err
	}
	if inbound.Port != t.Direct.Port {
		return fmt.Errorf("the tunnel %q brings uploads to port %d of this inbound; change the port on the tunnel card", t.Name, t.Direct.Port)
	}
	node, err := (&NodeService{}).GetById(t.NodeId)
	if err != nil {
		return err
	}
	inbound.StreamSettings, err = withDirectLeg(inbound.StreamSettings, node.ShareAddress(), t.Direct.Port)
	return err
}
