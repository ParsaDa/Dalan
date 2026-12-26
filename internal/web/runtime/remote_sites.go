package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/sitecheck"
	"github.com/mhsanaei/3x-ui/v3/internal/sitelog"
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

// SiteSyncRequest is the whole list of clients to record on a node and how far its visits were already copied.
type SiteSyncRequest struct {
	Emails []string `json:"emails"`
	Epoch  string   `json:"epoch"`
	Rev    int64    `json:"rev"`
}

// SiteSyncResult carries the visits that changed since; Epoch tells one installation of a node from the next.
type SiteSyncResult struct {
	Epoch string              `json:"epoch" example:"9f0c1b2a3d4e5f60"`
	Rows  []sitelog.SiteVisit `json:"rows"`
}

// SyncSites tells the node whose sites to record and collects what it recorded.
func (r *Remote) SyncSites(ctx context.Context, request SiteSyncRequest) (*SiteSyncResult, error) {
	env, err := r.do(ctx, http.MethodPost, "panel/api/sites/sync", request)
	if err != nil {
		return nil, knownToNode(err)
	}
	var result SiteSyncResult
	if err := json.Unmarshal(env.Obj, &result); err != nil {
		return nil, fmt.Errorf("decode recorded sites: %w", err)
	}
	if len(result.Rows) > sitelog.MaxSync {
		return nil, fmt.Errorf("the server sent %d recorded sites at once, more than %d", len(result.Rows), sitelog.MaxSync)
	}
	return &result, nil
}
