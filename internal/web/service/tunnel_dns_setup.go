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

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dnstunnel"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

// The steps of a setup, in order.
const (
	dnsStepToken   = "token"
	dnsStepExit    = "exit"
	dnsStepRecords = "records"
	dnsStepAnswer  = "answer"

	stepWait = "wait"
	stepRun  = "run"
	stepDone = "done"
	stepFail = "fail"
)

// dnsAnswerPatience is how long a new record may take until resolvers follow it.
var (
	dnsAnswerPatience = 5 * time.Minute
	dnsAnswerPause    = 5 * time.Second
	// dnsPublicResolvers are asked whether the records lead to the server abroad; tests replace them.
	dnsPublicResolvers = []string{"1.1.1.1:53", "8.8.8.8:53", "9.9.9.9:53"}
	dnsExitPort        = "53"
)

// DNSSetupRequest makes a new Master DNS tunnel, or checks and repairs the records of one with TunnelId.
type DNSSetupRequest struct {
	TunnelId int    `json:"tunnelId" example:"0"`
	Name     string `json:"name" example:"dns-frankfurt"`
	NodeId   int    `json:"nodeId" example:"3"`
	Address  string `json:"address" example:"203.0.113.7"`
	Engine   string `json:"engine" example:"both"`
	// ZoneId names a domain of the Cloudflare token. Without it, Domain is one whose records the operator makes.
	ZoneId string `json:"zoneId" example:"023e105f4ecef8ad9ca31a8372d0c353"`
	Domain string `json:"domain" example:"example.com"`
	// Inbounds leave through the new tunnel from the start.
	Inbounds []string `json:"inbounds"`
}

// DNSRecord is one record of a Master DNS tunnel, for people who make them by hand.
type DNSRecord struct {
	Type    string `json:"type" example:"NS"`
	Name    string `json:"name" example:"m.example.com"`
	Content string `json:"content" example:"n.example.com"`
}

// DNSSetupStep is one line of the progress of a setup.
type DNSSetupStep struct {
	ID     string `json:"id" example:"records"`
	State  string `json:"state" example:"done"`
	Detail string `json:"detail" example:""`
}

// DNSSetupState is the last setup this server ran, or runs now.
type DNSSetupState struct {
	Running  bool           `json:"running" example:"false"`
	Steps    []DNSSetupStep `json:"steps"`
	TunnelId int            `json:"tunnelId" example:"7"`
	Records  []DNSRecord    `json:"records"`
	// Link is the setup link for a server abroad that is not a node of this panel.
	Link string `json:"link" example:""`
}

type dnsSetups struct {
	mu    sync.Mutex
	state DNSSetupState
	stop  context.CancelFunc
}

var dnsSetup = &dnsSetups{}

func (d *dnsSetups) get() DNSSetupState {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.state
	s.Steps, s.Records = append([]DNSSetupStep{}, s.Steps...), append([]DNSRecord{}, s.Records...)
	return s
}

func (d *dnsSetups) change(f func(s *DNSSetupState)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f(&d.state)
}

// DNSSetup reports how far the setup is.
func (s *TunnelService) DNSSetup() DNSSetupState { return dnsSetup.get() }

// StopDNSSetup ends a setup that waits for resolvers; what is made stays.
func (s *TunnelService) StopDNSSetup() {
	dnsSetup.mu.Lock()
	defer dnsSetup.mu.Unlock()
	if dnsSetup.stop != nil {
		dnsSetup.stop()
	}
}

// StartDNSSetup runs a setup in the background.
func (s *TunnelService) StartDNSSetup(req DNSSetupRequest) error {
	steps := []DNSSetupStep{{ID: dnsStepExit, State: stepWait}, {ID: dnsStepAnswer, State: stepWait}}
	if req.ZoneId != "" {
		steps = []DNSSetupStep{
			{ID: dnsStepToken, State: stepWait},
			{ID: dnsStepExit, State: stepWait},
			{ID: dnsStepRecords, State: stepWait},
			{ID: dnsStepAnswer, State: stepWait},
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	dnsSetup.mu.Lock()
	defer dnsSetup.mu.Unlock()
	if dnsSetup.state.Running {
		stop()
		return errSetupRuns
	}
	dnsSetup.state, dnsSetup.stop = DNSSetupState{Running: true, Steps: steps}, stop
	go func() {
		defer stop()
		err := s.runDNSSetup(ctx, req)
		dnsSetup.change(func(st *DNSSetupState) {
			st.Running = false
			if i := slices.IndexFunc(st.Steps, func(step DNSSetupStep) bool { return step.State != stepDone }); err != nil && i >= 0 {
				st.Steps[i].State, st.Steps[i].Detail = stepFail, err.Error()
			}
		})
		if err != nil {
			logger.Warning("Master DNS setup:", err)
		}
	}()
	return nil
}

func setupStep(id, state, detail string) {
	dnsSetup.change(func(s *DNSSetupState) {
		for i := range s.Steps {
			if s.Steps[i].ID == id {
				s.Steps[i].State, s.Steps[i].Detail = state, detail
			}
		}
	})
}

func (s *TunnelService) runDNSSetup(ctx context.Context, req DNSSetupRequest) error {
	var (
		cf   *cloudflare
		zone CloudflareZone
		err  error
	)
	if req.ZoneId != "" {
		setupStep(dnsStepToken, stepRun, "")
		if cf, zone, err = s.openZone(ctx, req.ZoneId); err != nil {
			return err
		}
		req.Domain = zone.Name
		setupStep(dnsStepToken, stepDone, zone.Name)
	}
	setupStep(dnsStepExit, stepRun, "")
	t, err := s.dnsTunnelFor(ctx, req, cf)
	if err != nil {
		return err
	}
	records, err := dnsRecordsOf(*t)
	if err != nil {
		return err
	}
	link := ""
	if t.NodeId == 0 {
		if link, err = tunnel.SetupLink(*t); err != nil {
			return err
		}
	}
	dnsSetup.change(func(st *DNSSetupState) { st.TunnelId, st.Records, st.Link = t.Id, records, link })
	setupStep(dnsStepExit, stepDone, t.Address)
	if cf != nil {
		setupStep(dnsStepRecords, stepRun, "")
		if err := putRecords(ctx, cf, zone.ID, t.Name, records); err != nil {
			return err
		}
		setupStep(dnsStepRecords, stepDone, "")
	}
	setupStep(dnsStepAnswer, stepRun, "")
	if err := s.waitForAnswer(ctx, *t); err != nil {
		return err
	}
	setupStep(dnsStepAnswer, stepDone, "")
	return nil
}

func (s *TunnelService) openZone(ctx context.Context, id string) (*cloudflare, CloudflareZone, error) {
	token, err := (&CloudflareToken{}).read()
	if err != nil {
		return nil, CloudflareZone{}, err
	}
	cf := s.newCloudflare(token)
	zones, err := cf.zones(ctx)
	if err != nil {
		return nil, CloudflareZone{}, err
	}
	i := slices.IndexFunc(zones, func(z CloudflareZone) bool { return z.ID == id })
	if i < 0 {
		return nil, CloudflareZone{}, errors.New("the Cloudflare token cannot change this domain")
	}
	if zones[i].Status != "active" {
		return nil, CloudflareZone{}, fmt.Errorf("Cloudflare does not serve %s yet (%s): set its name servers at the registrar first", zones[i].Name, zones[i].Status)
	}
	return cf, zones[i], nil
}

// dnsTunnelFor gives the tunnel of a request, a new one unless it names one.
func (s *TunnelService) dnsTunnelFor(ctx context.Context, req DNSSetupRequest, cf *cloudflare) (*model.ServerTunnel, error) {
	if req.TunnelId > 0 {
		return s.getDNS(req.TunnelId)
	}
	domain, err := dnstunnel.CleanDomain(req.Domain)
	if err != nil {
		return nil, err
	}
	ip, err := exitIP(req.Address)
	if err != nil {
		return nil, err
	}
	names, err := s.freeDNSNames(ctx, domain, req.ZoneId, cf)
	if err != nil {
		return nil, err
	}
	spec := tunnel.PortalSpec{
		Name: req.Name, Address: ip.String(), Port: forwarder.DNSPort, Engine: model.TunnelEngineDNS, Transport: req.Engine,
		Mode: model.TunnelModeDirect, Options: map[string]any{forwarder.DNSMasterDomain: names[0], forwarder.DNSVayDomain: names[1]},
	}
	if req.NodeId > 0 {
		return s.CreateOnNode(req.NodeId, spec, req.Inbounds, "")
	}
	return s.CreatePortal(spec, req.Inbounds)
}

// freeDNSNames picks the shortest names below a domain that nothing uses yet: m and v for the engines, n for the
// name server. A second tunnel of the same domain gets m2, v2 and n2.
func (s *TunnelService) freeDNSNames(ctx context.Context, domain, zone string, cf *cloudflare) ([]string, error) {
	tunnels, err := s.GetAll()
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for _, t := range dnsTunnels(tunnels) {
		for _, key := range []string{forwarder.DNSMasterDomain, forwarder.DNSVayDomain} {
			v, _ := t.Options[key].(string)
			taken[v] = true
		}
	}
	for n := 1; n <= 20; n++ {
		end := "." + domain
		if n > 1 {
			end = fmt.Sprintf("%d.%s", n, domain)
		}
		names := []string{"m" + end, "v" + end, "n" + end}
		free := !taken[names[0]] && !taken[names[1]]
		for _, name := range names {
			if !free || cf == nil {
				break
			}
			there, err := cf.recordsAt(ctx, zone, name)
			if err != nil {
				return nil, err
			}
			free = len(there) == 0
		}
		if free {
			return names, nil
		}
	}
	return nil, fmt.Errorf("the names m, v and n below %s are all used", domain)
}

// dnsRecordsOf lists the records that lead the domains of a tunnel to its exit.
func dnsRecordsOf(t model.ServerTunnel) ([]DNSRecord, error) {
	ip, err := exitIP(t.Address)
	if err != nil {
		return nil, err
	}
	master, _ := t.Options[forwarder.DNSMasterDomain].(string)
	vay, _ := t.Options[forwarder.DNSVayDomain].(string)
	first, rest, _ := strings.Cut(master, ".")
	if master == "" {
		first, rest, _ = strings.Cut(vay, ".")
	}
	host := "n" + strings.TrimLeft(first, "abcdefghijklmnopqrstuvwxyz-") + "." + rest
	kind := "A"
	if ip.To4() == nil {
		kind = "AAAA"
	}
	out := []DNSRecord{{Type: kind, Name: host, Content: ip.String()}}
	for _, d := range []string{master, vay} {
		if d != "" {
			out = append(out, DNSRecord{Type: "NS", Name: d, Content: host})
		}
	}
	return out, nil
}

// putRecords writes the records of a tunnel and stops at one that somebody else made.
func putRecords(ctx context.Context, cf *cloudflare, zone, name string, records []DNSRecord) error {
	comment := cloudflareMark + ": " + name
	found := map[string][]cloudflareRecord{}
	for _, r := range records {
		there, err := cf.recordsAt(ctx, zone, r.Name)
		if err != nil {
			return err
		}
		for _, old := range there {
			if !old.isOurs() {
				return fmt.Errorf("%s already has a %s record that Dalan did not make, so it stays as it is. Remove it in Cloudflare if you do not need it", r.Name, old.Type)
			}
		}
		found[r.Name] = there
	}
	for _, r := range records {
		rec := cloudflareRecord{Type: r.Type, Name: r.Name, Content: r.Content, TTL: 300, Comment: comment}
		if r.Type != "NS" { // the orange cloud would answer in place of the server abroad
			rec.Proxied = new(bool)
		}
		if err := cf.put(ctx, zone, rec, found[r.Name]); err != nil {
			return fmt.Errorf("%s record for %s: %w", r.Type, r.Name, err)
		}
	}
	return nil
}

// waitForAnswer asks public resolvers for the domains until the exit answers each of them. While they are all
// blocked, an engine that has connected proves the same.
func (s *TunnelService) waitForAnswer(ctx context.Context, t model.ServerTunnel) error {
	ctx, cancel := context.WithTimeout(ctx, dnsAnswerPatience)
	defer cancel()
	var domains []string
	for _, key := range []string{forwarder.DNSMasterDomain, forwarder.DNSVayDomain} {
		if d, _ := t.Options[key].(string); d != "" {
			domains = append(domains, d)
		}
	}
	for {
		missing := slices.DeleteFunc(slices.Clone(domains), func(d string) bool { return askAny(ctx, dnsPublicResolvers, t.EngineSecret, d) })
		if len(missing) == 0 || tunnelUp(t) {
			return nil
		}
		setupStep(dnsStepAnswer, stepRun, strings.Join(missing, ", "))
		if !waitContext(ctx, dnsAnswerPause) {
			last, done := context.WithTimeout(context.Background(), 10*time.Second)
			defer done()
			if askAny(last, []string{net.JoinHostPort(t.Address, dnsExitPort)}, t.EngineSecret, missing[0]) {
				return fmt.Errorf("the server abroad answers, but resolvers do not find it through %s yet. New records can take up to an hour; the tunnel connects by itself then", strings.Join(missing, " and "))
			}
			return errors.New("the server abroad does not answer on UDP port 53. Open that port in its firewall and at its provider, then check again")
		}
	}
}

// askAny reports whether the exit answers through any of the servers.
func askAny(ctx context.Context, servers []string, secret, domain string) bool {
	answers := make(chan bool, len(servers))
	for _, r := range servers {
		go func() { answers <- dnstunnel.Ask(ctx, r, secret, domain) == nil }()
	}
	for range servers {
		if <-answers {
			return true
		}
	}
	return false
}

// CloudflareState says what the page may show about the token, which is never the token itself.
type CloudflareState struct {
	HasToken bool             `json:"hasToken" example:"true"`
	Zones    []CloudflareZone `json:"zones"`
	// Error is why the domains could not be read.
	Error string `json:"error" example:""`
}

// Cloudflare lists the domains of the stored token.
func (s *TunnelService) Cloudflare() CloudflareState {
	out := CloudflareState{HasToken: (&CloudflareToken{}).Has(), Zones: []CloudflareZone{}}
	if !out.HasToken {
		return out
	}
	token, err := (&CloudflareToken{}).read()
	if err == nil {
		var zones []CloudflareZone
		if zones, err = s.newCloudflare(token).zones(context.Background()); err == nil {
			out.Zones = zones
		}
	}
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

// SaveCloudflareToken stores a token once Cloudflare has shown a domain for it.
func (s *TunnelService) SaveCloudflareToken(token string) (CloudflareState, error) {
	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsAny(token, " \r\n\t") {
		return CloudflareState{}, errors.New("this is not a Cloudflare token")
	}
	zones, err := s.newCloudflare(token).zones(context.Background())
	if err != nil {
		return CloudflareState{}, err
	}
	if len(zones) == 0 {
		return CloudflareState{}, errors.New("this token sees no domain. Give it Zone Read and DNS Write for the domain")
	}
	if err := (&CloudflareToken{}).Save(token); err != nil {
		return CloudflareState{}, err
	}
	return CloudflareState{HasToken: true, Zones: zones}, nil
}

// ForgetCloudflareToken deletes the token here; the tunnels and their records go on.
func (s *TunnelService) ForgetCloudflareToken() error { return (&CloudflareToken{}).Forget() }

// DeleteDNS removes a tunnel at both ends, and its records at Cloudflare when asked to.
func (s *TunnelService) DeleteDNS(id int, records, here bool) error {
	t, err := s.getDNS(id)
	if err != nil {
		return err
	}
	if records {
		if err := s.removeRecords(context.Background(), *t); err != nil {
			return fmt.Errorf("the records at Cloudflare could not be removed, so nothing was: %w", err)
		}
	}
	if here {
		return s.DeleteHere(id)
	}
	return s.Delete(id)
}

func (s *TunnelService) removeRecords(ctx context.Context, t model.ServerTunnel) error {
	records, err := dnsRecordsOf(t)
	if err != nil {
		return err
	}
	token, err := (&CloudflareToken{}).read()
	if err != nil {
		return err
	}
	cf := s.newCloudflare(token)
	zones, err := cf.zones(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(zones, func(z CloudflareZone) bool { return strings.HasSuffix(records[0].Name, "."+z.Name) })
	if i < 0 {
		return errors.New("the Cloudflare token cannot change this domain")
	}
	for _, r := range records {
		there, err := cf.recordsAt(ctx, zones[i].ID, r.Name)
		if err != nil {
			return err
		}
		for _, old := range there {
			if old.isOurs() && old.Type == r.Type {
				if err := cf.remove(ctx, zones[i].ID, old); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
