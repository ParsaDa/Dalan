package service

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
)

// directTarget is the site a REALITY listener made here answers strangers as.
const directTarget = "www.speedtest.net:443"

// DirectValues is the XHTTP and REALITY part of a direct download inbound, which Dalan fills in.
type DirectValues struct {
	Path       string `json:"path" example:"/k3v9x2m1qa"`
	Target     string `json:"target" example:"www.speedtest.net:443"`
	ServerName string `json:"serverName" example:"www.speedtest.net"`
	PublicKey  string `json:"publicKey" example:"MzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzM"`
	PrivateKey string `json:"privateKey" example:"MzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzMzM"`
	ShortId    string `json:"shortId" example:"5c1b4f0e"`
}

func newDirectValues() (DirectValues, error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return DirectValues{}, err
	}
	short := make([]byte, 4)
	if _, err := rand.Read(short); err != nil {
		return DirectValues{}, err
	}
	host, _, _ := net.SplitHostPort(directTarget)
	return DirectValues{
		Path: "/" + strings.ToLower(random.Seq(10)), Target: directTarget, ServerName: host,
		PrivateKey: base64.RawURLEncoding.EncodeToString(key.Bytes()),
		PublicKey:  base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		ShortId:    hex.EncodeToString(short),
	}, nil
}

var directPath = regexp.MustCompile(`^/[A-Za-z0-9._~/-]{0,100}$`)

// checked refuses values the core could not use; the public key always follows from the private one.
func (v DirectValues) checked() (DirectValues, error) {
	raw, err := base64.RawURLEncoding.DecodeString(v.PrivateKey)
	if err != nil {
		return v, errors.New("the REALITY private key is not valid")
	}
	key, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return v, errors.New("the REALITY private key is not valid")
	}
	v.PublicKey = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	if !directPath.MatchString(v.Path) {
		return v, errors.New("the XHTTP path is not valid")
	}
	host, port, err := splitRealityTarget(v.Target)
	if err != nil {
		return v, err
	}
	v.Target = net.JoinHostPort(host, strconv.Itoa(port))
	if v.ServerName = strings.TrimSpace(v.ServerName); v.ServerName == "" {
		v.ServerName = host
	}
	if id, err := hex.DecodeString(v.ShortId); err != nil || len(id) > 8 {
		return v, errors.New("the REALITY short ID must be at most 8 hexadecimal bytes")
	}
	return v, nil
}

func directStream(v DirectValues, address string, port int) (string, error) {
	raw, err := json.Marshal(map[string]any{
		"network": "xhttp", "security": "reality",
		"xhttpSettings": map[string]any{"path": v.Path, "host": "", "mode": "auto"},
		"realitySettings": map[string]any{
			"show": false, "xver": 0, "target": v.Target, "serverNames": []string{v.ServerName},
			"privateKey": v.PrivateKey, "shortIds": []string{v.ShortId},
			"settings": map[string]any{"publicKey": v.PublicKey, "fingerprint": "chrome", "serverName": "", "spiderX": "/"},
		},
	})
	if err != nil {
		return "", err
	}
	return withDirectLeg(string(raw), address, port)
}

var errDirectShape = errors.New("this inbound serves a tunnel's direct download, so it must stay on XHTTP with REALITY; switch direct download off on the tunnel card first")

// withDirectLeg writes the download part of the link from the inbound's own path and REALITY keys, so an edit of
// either cannot leave users downloading with old ones.
func withDirectLeg(streamSettings, address string, port int) (string, error) {
	var stream map[string]any
	if err := json.Unmarshal([]byte(streamSettings), &stream); err != nil {
		return "", err
	}
	xhttp, _ := stream["xhttpSettings"].(map[string]any)
	reality, _ := stream["realitySettings"].(map[string]any)
	if stream["network"] != "xhttp" || stream["security"] != "reality" || xhttp == nil || reality == nil {
		return "", errDirectShape
	}
	if xhttp["mode"] == "stream-one" {
		return "", errors.New("direct download cannot use the XHTTP mode stream-one")
	}
	client, _ := reality["settings"].(map[string]any)
	leg := map[string]any{"path": xhttp["path"]}
	if host, _ := xhttp["host"].(string); host != "" {
		leg["host"] = host
	}
	xhttp["downloadSettings"] = map[string]any{
		"address": address, "port": port, "network": "xhttp", "security": "reality",
		"xhttpSettings": leg,
		"realitySettings": map[string]any{
			"serverName": firstOf(reality["serverNames"]), "shortId": firstOf(reality["shortIds"]),
			"publicKey": client["publicKey"], "fingerprint": orDefault(client["fingerprint"], "chrome"), "spiderX": orDefault(client["spiderX"], "/"),
		},
	}
	out, err := json.MarshalIndent(stream, "", "  ")
	return syncXhttpDownloadRequestShape(string(out)), err
}

func firstOf(list any) string {
	items, _ := list.([]any)
	if len(items) == 0 {
		return ""
	}
	first, _ := items[0].(string)
	return first
}

func orDefault(v any, fallback string) string {
	if s, _ := v.(string); s != "" {
		return s
	}
	return fallback
}

// directValuesOf reads the filled-in part back from a stored inbound.
func directValuesOf(streamSettings string) DirectValues {
	var stream struct {
		XHTTP struct {
			Path string `json:"path"`
		} `json:"xhttpSettings"`
		Reality struct {
			Target      string   `json:"target"`
			ServerNames []string `json:"serverNames"`
			ShortIds    []string `json:"shortIds"`
			PrivateKey  string   `json:"privateKey"`
			Settings    struct {
				PublicKey string `json:"publicKey"`
			} `json:"settings"`
		} `json:"realitySettings"`
	}
	_ = json.Unmarshal([]byte(streamSettings), &stream)
	v := DirectValues{
		Path: stream.XHTTP.Path, Target: stream.Reality.Target,
		PrivateKey: stream.Reality.PrivateKey, PublicKey: stream.Reality.Settings.PublicKey,
	}
	if len(stream.Reality.ServerNames) > 0 {
		v.ServerName = stream.Reality.ServerNames[0]
	}
	if len(stream.Reality.ShortIds) > 0 {
		v.ShortId = stream.Reality.ShortIds[0]
	}
	return v
}
