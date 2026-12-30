package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/dnspick"
	"github.com/mhsanaei/3x-ui/v3/internal/util/json_util"
)

// dnsTestTimeout covers resolvers that never answer, which are all asked at the same time.
const dnsTestTimeout = 25 * time.Second

// ErrNodeNoDNS means the node runs a version without the DNS page.
var ErrNodeNoDNS = errors.New("this server runs an older Dalan without the DNS page; update it")

func dnsError(err error) error {
	if nodeEndpointUnsupported(err) {
		return ErrNodeNoDNS
	}
	var refusal *remoteAPIError
	if errors.As(err, &refusal) {
		return errors.New(refusal.msg)
	}
	return err
}

// FetchDNS returns the DNS chosen on the node, and whether its Xray config lists resolvers by hand.
func (r *Remote) FetchDNS(ctx context.Context) (dnspick.Choice, bool, error) {
	env, err := r.do(ctx, http.MethodGet, "panel/api/dns/state", nil)
	if err != nil {
		return dnspick.Choice{}, false, dnsError(err)
	}
	var state struct {
		Choice dnspick.Choice `json:"choice"`
		Manual bool           `json:"manual"`
	}
	if err := json.Unmarshal(env.Obj, &state); err != nil {
		return dnspick.Choice{}, false, fmt.Errorf("decode the DNS of the node: %w", err)
	}
	return state.Choice, state.Manual, nil
}

// TestDNS makes the node ask the resolvers from its own internet.
func (r *Remote) TestDNS(ctx context.Context, own []string) ([]dnspick.Speed, error) {
	env, err := r.doWithTimeout(ctx, http.MethodPost, "panel/api/dns/test", map[string]any{"own": own}, dnsTestTimeout)
	if err != nil {
		return nil, dnsError(err)
	}
	// A node of another version may know some more resolvers.
	list, err := json_util.DecodeCappedList[dnspick.Speed](env.Obj, 4*len(dnspick.Catalog)+len(own))
	if err != nil {
		return nil, fmt.Errorf("decode DNS speeds: %w", err)
	}
	return list, nil
}

// ChooseDNS sets the DNS of the node, which tries it first.
func (r *Remote) ChooseDNS(ctx context.Context, c dnspick.Choice) error {
	_, err := r.doWithTimeout(ctx, http.MethodPost, "panel/api/dns/choose", map[string]any{"choice": c}, dnsTestTimeout)
	return dnsError(err)
}
