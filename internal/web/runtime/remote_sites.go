package runtime

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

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
