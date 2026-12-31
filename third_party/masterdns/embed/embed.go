// Package embed runs both ends of MasterDnsVPN inside another program, without its command line and files.
package embed

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"

	"masterdnsvpn-go/internal/client"
	"masterdnsvpn-go/internal/config"
	"masterdnsvpn-go/internal/logger"
	"masterdnsvpn-go/internal/security"
	"masterdnsvpn-go/internal/udpserver"
)

// Settings are configuration keys of MasterDnsVPN as its TOML files spell them, such as DOMAIN.
type Settings map[string]any

func (s Settings) encode(fixed Settings) (string, error) {
	all := maps.Clone(s)
	maps.Copy(all, fixed)
	raw, err := json.Marshal(all)
	return base64.StdEncoding.EncodeToString(raw), err
}

// Server answers the queries of one tunnel.
type Server struct{ s *udpserver.Server }

// NewServer makes the exit end in TCP mode; key has to have the length that the encryption method needs.
func NewServer(key string, settings Settings) (*Server, error) {
	encoded, err := settings.encode(Settings{"PROTOCOL_TYPE": "TCP"})
	if err != nil {
		return nil, err
	}
	cfg, err := config.LoadServerConfigFromJSONBase64(encoded)
	if err != nil {
		return nil, err
	}
	codec, err := security.NewCodecFromConfig(cfg, key)
	if err != nil {
		return nil, err
	}
	return &Server{udpserver.New(cfg, logger.New("MasterDNS", cfg.LogLevel), codec)}, nil
}

// Run keeps the sessions until ctx ends.
func (s *Server) Run(ctx context.Context) { s.s.RunEmbedded(ctx) }

// Handle gives the answer to one DNS query, nil for none.
func (s *Server) Handle(query []byte) []byte { return s.s.HandleQuery(query) }

// RunClient runs the entry end in TCP mode until ctx ends. The resolvers are read from a file, one in each line.
func RunClient(ctx context.Context, resolversFile string, settings Settings) error {
	encoded, err := settings.encode(Settings{"PROTOCOL_TYPE": "TCP"})
	if err != nil {
		return err
	}
	cfg, err := config.LoadClientConfigFromJSONBase64WithOverrides(encoded, config.ClientConfigOverrides{ResolversFilePath: &resolversFile})
	if err != nil {
		return err
	}
	app, err := client.BootstrapLoadedConfig(cfg, "")
	if err != nil {
		return err
	}
	return app.Run(ctx)
}
