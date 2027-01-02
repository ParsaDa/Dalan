package service

import (
	"fmt"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/dalan"
	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/forwarder"
)

// dalanStatusFile is where a Dalan tunnel that is meant to run reports what it does.
func (s *TunnelService) dalanStatusFile(id int) (string, error) {
	t, err := s.get(id)
	if err != nil {
		return "", err
	}
	if t.Engine != model.TunnelEngineDalan {
		return "", fmt.Errorf("tunnel %q is not a Dalan Tunnel, which alone has several ways to test", t.Name)
	}
	if !t.Enable {
		return "", fmt.Errorf("tunnel %q is disabled", t.Name)
	}
	return forwarder.DalanStatusFile(forwarderEngines[t.Engine].Dir, t.FileName()), nil
}

// StartDalanTest has a running tunnel test all its ways at both ends.
func (s *TunnelService) StartDalanTest(id int) (*dalan.DalanTest, error) {
	path, err := s.dalanStatusFile(id)
	if err != nil {
		return nil, err
	}
	return dalan.AskTest(path)
}

// DalanTest gives the last test of a tunnel's ways, nil when there was none.
func (s *TunnelService) DalanTest(id int) (*dalan.DalanTest, error) {
	path, err := s.dalanStatusFile(id)
	if err != nil {
		return nil, err
	}
	st, err := dalan.ReadStatus(path)
	if err != nil {
		return nil, err
	}
	return st.Test, nil
}

var dalanWayLabels = map[string]string{
	"https": "HTTPS", "back": "HTTPS from the other server", "backup": "HTTPS on the backup port", "cdn": "CDN",
	"raw": "raw TCP", "udp": "UDP", "ping": "ping", "pingBack": "ping from the other server",
}

// noWayOpen says why no way of a tunnel connects, as far as this server knows.
func noWayOpen(ways []dalan.DalanWay) string {
	var silent, known []string
	https, cdn := false, false
	for _, w := range ways {
		https, cdn = https || w.Way == "https", cdn || w.Way == "cdn"
		if label := dalanWayLabels[w.Way]; w.Error == "" {
			silent = append(silent, label)
		} else {
			known = append(known, label+": "+w.Error)
		}
	}
	text := "no way to the other server is open."
	if len(silent) > 0 {
		text += " Nothing came over " + strings.Join(silent, ", ") + "."
	}
	for _, k := range known {
		text += " " + k + "."
	}
	if https && !cdn {
		text += " This tunnel has no CDN domain, which is often the only way left while the internet is cut."
	}
	return text
}
