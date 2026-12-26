package linktest

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/mhsanaei/3x-ui/v3/internal/tunnel/identity"
)

const (
	linkPrefix  = "dalan-test://"
	wireVersion = 1
	certName    = "dalan-linktest"
	maxMessage  = 64 << 10
	writeWait   = 10 * time.Second
)

// invite is what a test link carries; Token authenticates both ends, so the link is a secret.
type invite struct {
	Version int    `json:"v"`
	Engine  string `json:"engine"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Token   string `json:"token"`
}

func (i invite) link() (string, error) {
	raw, err := json.Marshal(i)
	return linkPrefix + base64.RawURLEncoding.EncodeToString(raw), err
}

func (i invite) addr() string { return net.JoinHostPort(i.Host, strconv.Itoa(i.Port)) }

var (
	errNotALink = errors.New("this is not a connection test link; copy the whole link from the entry server")
	errOldLink  = errors.New("this link was made by an older Dalan; update the entry server and make a new link")
)

func parseLink(link string) (invite, error) {
	link = strings.TrimSpace(link)
	if strings.HasPrefix(link, "ctunnel-test://") {
		return invite{}, errOldLink
	}
	encoded, ok := strings.CutPrefix(link, linkPrefix)
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	var i invite
	if !ok || err != nil || json.Unmarshal(raw, &i) != nil {
		return invite{}, errNotALink
	}
	if i.Version != wireVersion {
		return invite{}, fmt.Errorf("the link is version %d and this panel reads version %d; run the same Dalan on both servers", i.Version, wireVersion)
	}
	if _, err := uuid.Parse(i.Token); err != nil || checkHost(i.Host) != nil || checkPort(i.Port) != nil {
		return invite{}, errNotALink
	}
	return i, nil
}

// checkHost wants a literal IPv4 address: raw carriers put it into packets and certificates name it.
func checkHost(host string) error {
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return fmt.Errorf("the address of this server must be its public IPv4 address, not %q", host)
	}
	return nil
}

func checkPort(port int) error {
	if port < 1 || port > 65533 {
		return fmt.Errorf("port %d is out of range; the test uses the port and the two after it", port)
	}
	return nil
}

// certificates are the two sides of a TLS session both ends derive from the token: neither needs to send one.
func certificates(token string) (server, client *tls.Config, err error) {
	certPEM, keyPEM, err := identity.Certificate(token, certName)
	if err != nil {
		return nil, nil, err
	}
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return nil, nil, err
	}
	block, _ := pem.Decode([]byte(certPEM))
	pinned := block.Bytes
	server = &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS13, NextProtos: []string{certName}}
	client = &tls.Config{
		MinVersion: tls.VersionTLS13, NextProtos: []string{certName}, ServerName: certName,
		InsecureSkipVerify: true, // the certificate is compared byte for byte below
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) != 1 || !bytes.Equal(raw[0], pinned) {
				return errWrongPeer
			}
			return nil
		},
	}
	return server, client, nil
}

var errWrongPeer = errors.New("another program answers on the port of the link, or the link belongs to an earlier test")

// message is one line of the control session. The exit asks (hello, method, ready, giveUp) and the entry answers
// (welcome, refuse, tunnel, row).
type message struct {
	Op      string           `json:"op"`
	Version int              `json:"v,omitempty"`
	Token   string           `json:"token,omitempty"`
	Speed   bool             `json:"speed,omitempty"`
	Plan    []LinkTestMethod `json:"plan,omitempty"`
	Index   int              `json:"index,omitempty"`
	Tunnel  string           `json:"tunnel,omitempty"`
	Row     *LinkTestRow     `json:"row,omitempty"`
	Code    string           `json:"code,omitempty"`
	Error   string           `json:"error,omitempty"`
}

const (
	opHello   = "hello"
	opWelcome = "welcome"
	opRefuse  = "refuse"
	opMethod  = "method"
	opTunnel  = "tunnel"
	opReady   = "ready"
	opGiveUp  = "giveUp"
	opRow     = "row"
)

func sameToken(a, b string) bool { return hmac.Equal([]byte(a), []byte(b)) }

// session is a control connection whose incoming messages are read in the background, so a peer that hangs up
// is noticed in the middle of a measurement: ctx ends with the connection.
type session struct {
	conn net.Conn
	ctx  context.Context
	in   chan message
	mu   sync.Mutex
}

func newSession(parent context.Context, conn net.Conn) *session {
	ctx, cancel := context.WithCancel(parent)
	s := &session{conn: conn, ctx: ctx, in: make(chan message)}
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	go func() {
		defer cancel()
		lines := bufio.NewScanner(conn)
		lines.Buffer(nil, maxMessage)
		for lines.Scan() {
			var m message
			if json.Unmarshal(lines.Bytes(), &m) != nil {
				return
			}
			select {
			case s.in <- m:
			case <-ctx.Done():
				return
			}
		}
	}()
	return s
}

func (s *session) send(m message) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(writeWait))
	_, err = s.conn.Write(append(raw, '\n'))
	return err
}

var errLost = errors.New("the connection between the two servers was lost")

// receive waits for the next message; wait 0 waits as long as the connection lives.
func (s *session) receive(wait time.Duration) (message, error) {
	var late <-chan time.Time
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		late = timer.C
	}
	select {
	case m := <-s.in:
		return m, nil
	case <-late:
	case <-s.ctx.Done():
	}
	return message{}, errLost
}
