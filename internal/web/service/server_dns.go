package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/dnspick"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const serverDNSKey = "serverDns"

// DNSServer is a server whose DNS can be chosen: this one, or a node it manages.
type DNSServer struct {
	Key string `json:"key" example:"node:2"`
	// Name is empty for this server.
	Name string `json:"name" example:"Frankfurt"`
}

// DNSPage is what the DNS page shows before anything is measured.
type DNSPage struct {
	Providers []dnspick.Provider `json:"providers"`
	Servers   []DNSServer        `json:"servers"`
}

// DNSState is the DNS one server uses now.
type DNSState struct {
	InUse dnspick.Choice `json:"choice"`
	// Manual tells that the admin listed resolvers in the Xray config, which a choice here takes the place of.
	Manual bool `json:"manual" example:"false"`
}

type ServerDNSService struct {
	settings SettingService
	xray     XrayService
	tunnels  TunnelService
	nodes    NodeService
}

func (s *ServerDNSService) Page() (DNSPage, error) {
	page := DNSPage{Providers: dnspick.Catalog, Servers: []DNSServer{{Key: SitePathDirect}}}
	nodes, err := s.nodes.ListOperational()
	if err != nil {
		return DNSPage{}, err
	}
	for _, n := range nodes {
		if n.Enable {
			page.Servers = append(page.Servers, DNSServer{Key: SitePathNode + ":" + strconv.Itoa(n.Id), Name: n.Name})
		}
	}
	return page, nil
}

// onNode returns the id of the node a server key names, and false for this server.
func onNode(key string) (int, bool, error) {
	if key == "" || key == SitePathDirect {
		return 0, false, nil
	}
	ref, ok := strings.CutPrefix(key, SitePathNode+":")
	id, err := strconv.Atoi(ref)
	if !ok || err != nil {
		return 0, false, fmt.Errorf("%q is not a server", key)
	}
	return id, true, nil
}

func storedDNS(db *gorm.DB) (dnspick.Choice, error) {
	var c dnspick.Choice
	raw, err := getStringSetting(db, serverDNSKey)
	if err != nil || raw == "" {
		return c, err
	}
	return c, json.Unmarshal([]byte(raw), &c)
}

func (s *ServerDNSService) State(ctx context.Context, server string) (DNSState, error) {
	id, remote, err := onNode(server)
	if err != nil {
		return DNSState{}, err
	}
	if remote {
		var state DNSState
		node, err := s.tunnels.remoteFor(id)
		if err != nil {
			return state, err
		}
		state.InUse, state.Manual, err = node.FetchDNS(ctx)
		return state, err
	}
	choice, err := storedDNS(database.GetDB())
	return DNSState{InUse: choice, Manual: s.manual()}, err
}

func (s *ServerDNSService) manual() bool {
	template, err := s.settings.GetXrayConfigTemplate()
	if err != nil {
		return false
	}
	var cfg struct {
		DNS struct {
			Servers []json.RawMessage `json:"servers"`
		} `json:"dns"`
	}
	return json.Unmarshal([]byte(template), &cfg) == nil && len(cfg.DNS.Servers) > 0
}

// Test asks every known resolver, and the given addresses of the admin's own, from one server.
func (s *ServerDNSService) Test(ctx context.Context, server string, own []string) ([]dnspick.Speed, error) {
	if len(own) > dnspick.MaxOwn {
		return nil, fmt.Errorf("at most %d addresses can be tested at once", dnspick.MaxOwn)
	}
	providers := append([]dnspick.Provider{}, dnspick.Catalog...)
	for _, address := range own {
		p, err := dnspick.Find(address)
		if err != nil {
			return nil, err
		}
		if p.Kind == dnspick.KindOwn {
			providers = append(providers, p)
		}
	}
	id, remote, err := onNode(server)
	if err != nil {
		return nil, err
	}
	if remote {
		node, err := s.tunnels.remoteFor(id)
		if err != nil {
			return nil, err
		}
		return node.TestDNS(ctx, own)
	}
	return dnspick.Measure(ctx, providers), nil
}

// Choose stores the DNS of one server and puts it to work. A main DNS that does not answer there is refused,
// because every site its users open would stop.
func (s *ServerDNSService) Choose(ctx context.Context, server string, c dnspick.Choice) error {
	if err := c.Validate(); err != nil {
		return err
	}
	id, remote, err := onNode(server)
	if err != nil {
		return err
	}
	if remote {
		node, err := s.tunnels.remoteFor(id)
		if err != nil {
			return err
		}
		return node.ChooseDNS(ctx, c)
	}
	if c.Main != "" {
		main, err := dnspick.Find(c.Main)
		if err != nil {
			return err
		}
		if !dnspick.Measure(ctx, []dnspick.Provider{main})[0].Answers(main, c.Doh) {
			return fmt.Errorf("%s does not answer from this server, so nothing was changed", main.Name)
		}
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := s.settings.saveSetting(serverDNSKey, string(raw)); err != nil {
		return err
	}
	s.xray.SetToNeedRestart()
	return nil
}

func injectServerDNS(db *gorm.DB, cfg *xray.Config) error {
	c, err := storedDNS(db)
	if err != nil {
		return errors.Join(errors.New("read the chosen DNS"), err)
	}
	return dnspick.Apply(cfg, c)
}
