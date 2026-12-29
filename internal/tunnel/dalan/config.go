package dalan

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
)

const (
	defaultConnections = 8
	maxConnections     = 64
	minSecret          = 16
)

// Forward is a port the entry end opens and the address the exit end delivers it to.
type Forward struct {
	Listen string `json:"listen,omitempty"`
	Target string `json:"target,omitempty"`
	UDP    bool   `json:"udp,omitempty"`
}

// Config is one end of a tunnel. The end with Listen waits for the end with Dial; either may be the entry.
type Config struct {
	Entry  bool   `json:"entry"`
	Secret string `json:"secret"`
	Listen string `json:"listen,omitempty"`
	Cert   string `json:"cert,omitempty"`
	Key    string `json:"key,omitempty"`
	Dial   string `json:"dial,omitempty"`
	Domain string `json:"domain,omitempty"`
	// Connections is how many HTTPS connections the dialling end keeps; RotateMB replaces each after so much data.
	Connections int       `json:"connections,omitempty"`
	RotateMB    int       `json:"rotateMB,omitempty"`
	Forwards    []Forward `json:"forwards"`
}

// Load reads the file of one end.
func Load(path string) (Config, error) {
	var c Config
	b, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if c.Connections == 0 {
		c.Connections = defaultConnections
	}
	return c, c.Validate()
}

// Validate says what is missing before anything is opened.
func (c Config) Validate() error {
	if len(c.Secret) < minSecret {
		return fmt.Errorf("the secret needs at least %d characters", minSecret)
	}
	if (c.Listen == "") == (c.Dial == "") {
		return errors.New("one end listens and the other dials: set listen or dial")
	}
	if c.Listen != "" && (c.Cert == "" || c.Key == "") {
		return errors.New("the end that listens needs a certificate and its key")
	}
	if c.Dial != "" {
		if c.Domain == "" {
			return errors.New("the end that dials needs the domain of the other")
		}
		if c.Connections < 1 || c.Connections > maxConnections {
			return fmt.Errorf("connections must be 1 to %d", maxConnections)
		}
		if c.RotateMB < 0 {
			return errors.New("rotateMB cannot be negative")
		}
	}
	if len(c.Forwards) == 0 {
		return errors.New("the tunnel forwards no port")
	}
	for i, f := range c.Forwards {
		addr := f.Target
		if c.Entry {
			addr = f.Listen
		}
		if _, _, err := net.SplitHostPort(addr); err != nil {
			return fmt.Errorf("forward %d: %w", i+1, err)
		}
	}
	return nil
}
