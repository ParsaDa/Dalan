package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/crypto/nodetoken"
	"github.com/mhsanaei/3x-ui/v3/internal/files"
	"github.com/mhsanaei/3x-ui/v3/internal/util/netsafe"
	"github.com/mhsanaei/3x-ui/v3/internal/util/wirecodec"
)

const (
	filesTimeout      = 30 * time.Second
	filesChunkTimeout = 5 * time.Minute
	filesRoute        = "panel/api/files/"
)

// ErrNodeNoFiles means the node runs a version without the file manager.
var ErrNodeNoFiles = errors.New("this server runs an older Dalan without the file manager; update it")

func filesError(err error) error {
	if nodeEndpointUnsupported(err) {
		return ErrNodeNoFiles
	}
	var refusal *remoteAPIError
	if errors.As(err, &refusal) {
		return errors.New(refusal.msg)
	}
	return err
}

// FilesCall asks the file manager of the node; a nil body makes it a GET. The answer goes into out.
func (r *Remote) FilesCall(ctx context.Context, route string, query url.Values, body, out any) error {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	if len(query) > 0 {
		route += "?" + query.Encode()
	}
	env, err := r.doWithTimeout(ctx, method, filesRoute+route, body, filesTimeout)
	if err != nil {
		return filesError(err)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(env.Obj, out); err != nil {
		return fmt.Errorf("decode the answer of the node: %w", err)
	}
	return nil
}

// FilesOpen starts a download from the node. The caller closes the body, which has no time limit.
func (r *Remote) FilesOpen(ctx context.Context, route string, query url.Values, header http.Header) (*http.Response, error) {
	ctx, cancel := context.WithCancel(ctx)
	req, client, err := r.filesRequest(ctx, http.MethodGet, route, query, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	for _, name := range []string{"Range", "If-Range", "If-Modified-Since"} {
		if v := header.Get(name); v != "" {
			req.Header.Set(name, v)
		}
	}
	// Without this Go asks for gzip and unpacks it, which loses the length.
	req.Header.Set("Accept-Encoding", "identity")
	// The transfer itself has no limit, but a node that says nothing must not hold a visitor forever.
	silent := time.AfterFunc(filesTimeout, cancel)
	resp, err := client.Do(req)
	silent.Stop()
	if err != nil {
		cancel()
		return nil, remoteIOError(err)
	}
	resp.Body = cancelingBody{resp.Body, cancel}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusPartialContent, http.StatusNotModified, http.StatusRequestedRangeNotSatisfiable:
		return resp, nil
	}
	defer resp.Body.Close()
	return nil, filesRefusal(resp)
}

type cancelingBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b cancelingBody) Close() error {
	defer b.cancel()
	return b.ReadCloser.Close()
}

// FilesAppend sends the next part of an upload to the node.
func (r *Remote) FilesAppend(ctx context.Context, id string, offset int64, part []byte) (files.FileUpload, error) {
	var up files.FileUpload
	ctx, cancel := context.WithTimeout(ctx, filesChunkTimeout)
	defer cancel()
	query := url.Values{"id": {id}, "offset": {strconv.FormatInt(offset, 10)}}
	req, client, err := r.filesRequest(ctx, http.MethodPost, "upload/chunk", query, bytes.NewReader(part))
	if err != nil {
		return up, err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return up, remoteIOError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return up, filesRefusal(resp)
	}
	var env envelope
	if err := json.NewDecoder(io.LimitReader(resp.Body, errBodyDiagBytes)).Decode(&env); err != nil {
		return up, fmt.Errorf("decode the answer of the node: %w", err)
	}
	if !env.Success {
		return up, errors.New(env.Msg)
	}
	return up, json.Unmarshal(env.Obj, &up)
}

func filesRefusal(resp *http.Response) error {
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		return ErrNodeNoFiles
	}
	var env envelope
	if json.NewDecoder(io.LimitReader(resp.Body, errBodyDiagBytes)).Decode(&env) == nil && env.Msg != "" {
		return errors.New(env.Msg)
	}
	return fmt.Errorf("the node answered %s", resp.Status)
}

// filesRequest prepares a call whose body or answer is a file, which do() would hold in memory whole.
func (r *Remote) filesRequest(ctx context.Context, method, route string, query url.Values, body io.Reader) (*http.Request, *http.Client, error) {
	if r.node.ApiToken == "" && r.node.TlsVerifyMode != "mtls" {
		return nil, nil, errors.New("node has no API token configured")
	}
	base, err := r.baseURL()
	if err != nil {
		return nil, nil, err
	}
	ctx = netsafe.ContextWithAllowPrivate(ctx, r.node.AllowPrivateAddress)
	req, err := http.NewRequestWithContext(ctx, method, base+filesRoute+route+"?"+query.Encode(), body)
	if err != nil {
		return nil, nil, err
	}
	if r.node.ApiToken != "" {
		token, err := nodetoken.Decrypt(r.node.Id, r.node.ApiToken)
		if err != nil {
			return nil, nil, fmt.Errorf("decrypt node token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set(wirecodec.MasterPushHeader, "1")
	client, err := r.httpClient()
	if err != nil {
		return nil, nil, err
	}
	patient := *client
	patient.Timeout = 0
	return req, &patient, nil
}
