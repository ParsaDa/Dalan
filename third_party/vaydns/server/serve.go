package server

import (
	"errors"
	"net"

	log "github.com/sirupsen/logrus"

	"github.com/net2share/vaydns/dns"
	"github.com/net2share/vaydns/turbotunnel"
)

// Settings are what vaydns-server takes on its command line, for a program that has it built in.
type Settings struct {
	PrivKey  []byte
	Domains  []string
	Upstream string
	// Conn carries the queries of Domains; Listener, if set, those over TCP. Closing Conn ends Serve.
	Conn     net.PacketConn
	Listener net.Listener
}

func init() { recordType = allTypes }

// Quiet keeps everything below a warning out of the log.
func Quiet() { log.SetLevel(log.WarnLevel) }

// Serve answers the queries that arrive on Conn until it is closed.
func Serve(s Settings) error {
	var names []dns.Name
	for _, d := range s.Domains {
		name, err := parseDomain(d)
		if err != nil {
			return err
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		return errors.New("no domain")
	}
	served, err := newDomains(names)
	if err != nil {
		return err
	}
	queue := turbotunnel.QueueSize
	return run(s.PrivKey, served, s.Upstream, s.Conn, s.Listener, nil, defaultIdleTimeout, defaultKeepAlive,
		queue, queue/2, turbotunnel.DefaultQueueOverflowMode, turbotunnel.WireConfig{})
}
