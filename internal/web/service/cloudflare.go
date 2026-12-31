package service

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/tunnelroute"
)

const (
	cloudflareTokenKey = "cloudflareToken"
	cloudflareTimeout  = 12 * time.Second
	// cloudflareMark starts the comment of every record Dalan makes; a record without it is never touched.
	cloudflareMark = "Dalan Master DNS"
)

// cloudflareAPI is replaced by tests.
var cloudflareAPI = "https://api.cloudflare.com/client/v4"

// CloudflareZone is one domain that the stored token can change.
type CloudflareZone struct {
	ID     string `json:"id" example:"023e105f4ecef8ad9ca31a8372d0c353"`
	Name   string `json:"name" example:"example.com"`
	Status string `json:"status" example:"active"`
}

type cloudflareRecord struct {
	ID      string `json:"id,omitempty"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
	Proxied *bool  `json:"proxied,omitempty"`
	Comment string `json:"comment,omitempty"`
}

func (r cloudflareRecord) isOurs() bool { return strings.HasPrefix(r.Comment, cloudflareMark) }

// cloudflare calls the API with one token, over the first way that reaches it.
type cloudflare struct {
	token   string
	clients []*http.Client
}

// newCloudflare tries this server's own way first and then every entry tunnel, since Iran may block the API.
func (s *TunnelService) newCloudflare(token string) *cloudflare {
	c := &cloudflare{token: token, clients: []*http.Client{(&SettingService{}).NewProxiedHTTPClient(cloudflareTimeout)}}
	tunnels, err := s.GetAll()
	if err != nil {
		return c
	}
	for _, t := range tunnels {
		if tunnelroute.Routable(t) {
			if check := tunnelWatch.Get(t.Id); check == nil || !check.Down {
				c.clients = append(c.clients, &http.Client{
					Timeout: cloudflareTimeout, Transport: &http.Transport{DialContext: tunnelroute.RelayDial(t), DisableKeepAlives: true},
				})
			}
		}
	}
	return c
}

var errCloudflareToken = errors.New("Cloudflare refused the token. Make it with the permissions DNS Write and Zone Read for this domain")

// call sends one request and reads result into out.
func (c *cloudflare) call(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	var resp *http.Response
	var err error
	for i, client := range c.clients {
		req, reqErr := http.NewRequestWithContext(ctx, method, cloudflareAPI+path, bytes.NewReader(payload))
		if reqErr != nil {
			return reqErr
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Content-Type", "application/json")
		if resp, err = client.Do(req); err == nil {
			c.clients = append([]*http.Client{client}, slices.Delete(slices.Clone(c.clients), i, i+1)...)
			break
		}
	}
	if err != nil {
		return fmt.Errorf("Cloudflare cannot be reached from this server, neither directly nor through a tunnel: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	var reply struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
		Errors  []struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	jsonErr := json.Unmarshal(raw, &reply)
	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden && jsonErr == nil:
		return errCloudflareToken
	case jsonErr != nil:
		return fmt.Errorf("Cloudflare gave an answer that is not its API (HTTP %d); a filter may be in the way", resp.StatusCode)
	case !reply.Success && len(reply.Errors) > 0:
		if e := reply.Errors[0]; e.Code == 6003 || e.Code == 9109 || e.Code == 10000 {
			return errCloudflareToken
		}
		return fmt.Errorf("Cloudflare: %s", reply.Errors[0].Message)
	case !reply.Success:
		return fmt.Errorf("Cloudflare refused the request (HTTP %d)", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(reply.Result, out)
}

func (c *cloudflare) zones(ctx context.Context) ([]CloudflareZone, error) {
	all := []CloudflareZone{}
	for page := 1; page <= 20; page++ {
		var some []CloudflareZone
		if err := c.call(ctx, http.MethodGet, fmt.Sprintf("/zones?per_page=50&page=%d", page), nil, &some); err != nil {
			return nil, err
		}
		all = append(all, some...)
		if len(some) < 50 {
			break
		}
	}
	return all, nil
}

func (c *cloudflare) recordsAt(ctx context.Context, zone, name string) ([]cloudflareRecord, error) {
	var out []cloudflareRecord
	err := c.call(ctx, http.MethodGet, "/zones/"+url.PathEscape(zone)+"/dns_records?per_page=100&name.exact="+url.QueryEscape(name), nil, &out)
	return slices.DeleteFunc(out, func(r cloudflareRecord) bool { return !strings.EqualFold(r.Name, name) }), err
}

// put makes a record, or corrects the one that Dalan made before.
func (c *cloudflare) put(ctx context.Context, zone string, r cloudflareRecord, there []cloudflareRecord) error {
	path := "/zones/" + url.PathEscape(zone) + "/dns_records"
	for _, old := range there {
		if !old.isOurs() || old.Type != r.Type {
			continue
		}
		if strings.EqualFold(old.Content, r.Content) && (old.Proxied == nil || !*old.Proxied) {
			return nil
		}
		return c.call(ctx, http.MethodPut, path+"/"+url.PathEscape(old.ID), r, nil)
	}
	return c.call(ctx, http.MethodPost, path, r, nil)
}

func (c *cloudflare) remove(ctx context.Context, zone string, r cloudflareRecord) error {
	return c.call(ctx, http.MethodDelete, "/zones/"+url.PathEscape(zone)+"/dns_records/"+url.PathEscape(r.ID), nil, nil)
}

// CloudflareToken keeps the token of this panel. It is encrypted with a key beside the database, so a backup of
// the database alone does not give it away.
type CloudflareToken struct{ settings SettingService }

func cloudflareKeyFile() string { return filepath.Join(config.GetDBFolderPath(), "cloudflare.key") }

func cloudflareCipher(create bool) (cipher.AEAD, error) {
	key, err := os.ReadFile(cloudflareKeyFile())
	if errors.Is(err, os.ErrNotExist) && create {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		err = os.WriteFile(cloudflareKeyFile(), key, 0o600)
	}
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (c *CloudflareToken) Save(token string) error {
	aead, err := cloudflareCipher(true)
	if err != nil {
		return err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	return c.settings.setString(cloudflareTokenKey, base64.StdEncoding.EncodeToString(aead.Seal(nonce, nonce, []byte(token), nil)))
}

func (c *CloudflareToken) Forget() error {
	return errors.Join(c.settings.setString(cloudflareTokenKey, ""), ignoreMissing(os.Remove(cloudflareKeyFile())))
}

func ignoreMissing(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Has says whether a token is stored, without opening it.
func (c *CloudflareToken) Has() bool {
	v, err := c.settings.getString(cloudflareTokenKey)
	return err == nil && v != ""
}

var errNoCloudflareToken = errors.New("add a Cloudflare token first")

func (c *CloudflareToken) read() (string, error) {
	stored, err := c.settings.getString(cloudflareTokenKey)
	if err != nil {
		return "", err
	}
	if stored == "" {
		return "", errNoCloudflareToken
	}
	raw, err := base64.StdEncoding.DecodeString(stored)
	if err != nil {
		return "", err
	}
	aead, err := cloudflareCipher(false)
	if err != nil || len(raw) < aead.NonceSize() {
		return "", errors.New("the stored Cloudflare token cannot be opened on this server; add it again")
	}
	token, err := aead.Open(nil, raw[:aead.NonceSize()], raw[aead.NonceSize():], nil)
	if err != nil {
		return "", errors.New("the stored Cloudflare token cannot be opened on this server; add it again")
	}
	return string(token), nil
}
