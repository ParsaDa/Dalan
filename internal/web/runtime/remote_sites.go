package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/cdnscan"
	"github.com/mhsanaei/3x-ui/v3/internal/gameping"
	"github.com/mhsanaei/3x-ui/v3/internal/sitecheck"
	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
)

// siteCheckTimeout covers one batch, whose services are asked at the same time.
const siteCheckTimeout = 30 * time.Second

// SiteCheckRequest names the services one call tests: ids of the built-in list and addresses the admin added.
type SiteCheckRequest struct {
	Ids    []string `json:"ids"`
	Custom []string `json:"custom"`
}

// CheckSites makes the node test services from its own internet.
func (r *Remote) CheckSites(ctx context.Context, request SiteCheckRequest) ([]sitecheck.SiteResult, error) {
	env, err := r.doWithTimeout(ctx, http.MethodPost, "panel/api/sites/check/run", request, siteCheckTimeout)
	if err != nil {
		return nil, knownToNode(err)
	}
	list, err := json_util.DecodeCappedList[sitecheck.SiteResult](env.Obj, len(request.Ids)+len(request.Custom))
	if err != nil {
		return nil, fmt.Errorf("decode service results: %w", err)
	}
	return list, nil
}

// ErrNodeOutdated means the node runs a version from before 0.8.1, which knows neither services nor sites.
var ErrNodeOutdated = errors.New("this server needs Dalan 0.8.1 or newer")

func knownToNode(err error) error {
	if nodeEndpointUnsupported(err) {
		return ErrNodeOutdated
	}
	return err
}

// GamePingRequest asks a node to ping the first of some match servers that answers.
type GamePingRequest struct {
	Addrs []netip.Addr `json:"addrs"`
	Count int          `json:"count"`
	GapMs int          `json:"gapMs"`
}

// GamePingAnswer holds the echoes; Target is empty when no address answered.
type GamePingAnswer struct {
	Target string          `json:"target" example:"162.62.62.152"`
	Trips  []gameping.Trip `json:"trips"`
}

// ErrNodeNoGame means the node runs a version without the game test.
var ErrNodeNoGame = errors.New("this server runs an older Dalan without the game test; update it")

// PingGame makes the node ping a match server from its own internet.
func (r *Remote) PingGame(ctx context.Context, request GamePingRequest) (GamePingAnswer, error) {
	length := time.Duration(request.Count*request.GapMs) * time.Millisecond
	env, err := r.doWithTimeout(ctx, http.MethodPost, "panel/api/sites/game/run", request, length+siteCheckTimeout)
	if nodeEndpointUnsupported(err) {
		return GamePingAnswer{}, ErrNodeNoGame
	}
	if err != nil {
		return GamePingAnswer{}, err
	}
	var answer GamePingAnswer
	if err := json.Unmarshal(env.Obj, &answer); err != nil {
		return GamePingAnswer{}, fmt.Errorf("decode game echoes: %w", err)
	}
	if len(answer.Trips) > request.Count {
		return GamePingAnswer{}, errors.New("the node sent more echoes than it was asked for")
	}
	return answer, nil
}

// CDNCheckRequest asks a node to try some servers of a CDN, for the tunnel of that name on the node, for the site of
// a domain, or without either only for an answer.
type CDNCheckRequest struct {
	Addrs  []netip.Addr `json:"addrs"`
	Tunnel string       `json:"tunnel"`
	Domain string       `json:"domain"`
	// Load sends data too.
	Load bool `json:"load"`
}

// ErrNodeNoCDNScan means the node runs a version without the CDN scanner.
var ErrNodeNoCDNScan = errors.New("this server runs an older Dalan without the CDN scanner; update it to 0.8.4")

// CheckCDN makes the node try servers of a CDN from its own internet.
func (r *Remote) CheckCDN(ctx context.Context, request CDNCheckRequest) ([]cdnscan.CDNCheck, error) {
	env, err := r.doWithTimeout(ctx, http.MethodPost, "panel/api/sites/cdn/run", request, siteCheckTimeout)
	if nodeEndpointUnsupported(err) {
		return nil, ErrNodeNoCDNScan
	}
	if err != nil {
		return nil, err
	}
	list, err := json_util.DecodeCappedList[cdnscan.CDNCheck](env.Obj, len(request.Addrs))
	if err != nil {
		return nil, fmt.Errorf("decode the answers of the CDN: %w", err)
	}
	if len(list) != len(request.Addrs) {
		return nil, errors.New("the node did not answer for every address")
	}
	return list, nil
}
