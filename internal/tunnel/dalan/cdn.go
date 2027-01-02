package dalan

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	utls "github.com/refraction-networking/utls"
)

// A CDN opens the TLS of its visitors and passes on WebSocket messages. So on this way the ends prove themselves
// with a greeting as on UDP, and every message is sealed once more with keys the CDN does not have.
const (
	cdnHello    = "dalan cdn hello"
	cdnAnswer   = "dalan cdn answer"
	cdnMessage  = maxRecord + batchBytes + sealSize
	userAgent   = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36"
	defaultPort = "443"
)

var (
	errCDNRefused = errors.New("the CDN did not pass the connection on: check that the domain leads to the port of this tunnel over HTTPS and that WebSocket is on")
	errCDNCut     = errors.New("the CDN answers, but it gets no answer from the server behind it: the way between that server of the CDN and the tunnel is cut, or the domain leads to another address or port")
)

// sealedMessages turns a WebSocket into a stream of bytes only the two ends can read.
type sealedMessages struct {
	ws       *websocket.Conn
	keys     linkKeys
	sent     uint64
	received uint64
	rest     []byte
	write    sync.Mutex
}

func (c *sealedMessages) Write(p []byte) (int, error) {
	c.write.Lock()
	defer c.write.Unlock()
	err := c.ws.WriteMessage(websocket.BinaryMessage, c.keys.seal.Seal(nil, nonce(c.sent), p, nil))
	c.sent++
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *sealedMessages) Read(p []byte) (int, error) {
	for len(c.rest) == 0 {
		kind, b, err := c.ws.ReadMessage()
		if err != nil {
			return 0, err
		}
		if kind != websocket.BinaryMessage {
			return 0, errBadRecord
		}
		if c.rest, err = c.keys.open.Open(b[:0], nonce(c.received), b, nil); err != nil {
			return 0, errBadRecord
		}
		c.received++
	}
	n := copy(p, c.rest)
	c.rest = c.rest[n:]
	return n, nil
}

func (c *sealedMessages) Close() error { return c.ws.Close() }

// cdnAddr splits what the user typed, a domain with or without a port.
func cdnAddr(s string) (addr, domain string) {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		host, port = s, defaultPort
	}
	return net.JoinHostPort(host, port), host
}

// dialCDN opens a connection through the server of the CDN at edge.
func dialCDN(ctx context.Context, edge, cdn, secret string, h hello) (io.ReadWriteCloser, error) {
	ctx, cancel := context.WithTimeout(ctx, handshakeWait)
	defer cancel()
	addr, domain := cdnAddr(cdn)
	answers := false
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := newSalt()
	token := sealGreeting(secret, salt, nil, cdnHello, append(key.PublicKey().Bytes(), h.bytes()...))
	dialer := websocket.Dialer{
		ReadBufferSize: batchBytes, WriteBufferSize: batchBytes,
		NetDialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			raw, err := (&net.Dialer{Control: tuneSocket}).DialContext(ctx, "tcp", edge)
			if err != nil {
				return nil, err
			}
			c, err := chromeTLS(ctx, raw, domain, utls.VersionTLS12) // some sites of a CDN allow no newer one
			if err != nil {
				_ = raw.Close()
				return nil, fmt.Errorf("TLS with %s: %w", domain, err)
			}
			answers = true
			return c, nil
		},
	}
	ws, res, err := dialer.DialContext(ctx, "wss://"+strings.TrimSuffix(addr, ":"+defaultPort)+"/ws", http.Header{
		"Origin": {"https://" + domain}, "User-Agent": {userAgent}, "Cache-Control": {"no-cache"}, "Pragma": {"no-cache"},
		"Cookie": {cookieName + "=" + base64.RawURLEncoding.EncodeToString(token)},
	})
	if res != nil { // after an upgrade the body is empty, and closing it leaves the connection open
		_ = res.Body.Close()
	}
	if err != nil {
		if answers && errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return nil, errCDNCut
		}
		if errors.Is(err, websocket.ErrBadHandshake) {
			if res.StatusCode >= http.StatusInternalServerError {
				return nil, fmt.Errorf("%w (it answered %s)", errCDNCut, res.Status)
			}
			return nil, fmt.Errorf("%w (it answered %s)", errCDNRefused, res.Status)
		}
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = ws.NetConn().SetDeadline(time.Unix(1, 0)) })
	defer stop()
	ws.SetReadLimit(cdnMessage)
	_, b, err := ws.ReadMessage()
	if err != nil {
		_ = ws.Close()
		return nil, err
	}
	theirs, plain, ok := openGreeting(secret, b, salt, cdnAnswer)
	if !ok || len(plain) != 33 {
		_ = ws.Close()
		return nil, errNotDalan
	}
	if plain[32] != statusJoined {
		_ = ws.Close()
		return nil, errSessionGone
	}
	keys, ok := sessionKeys(secret, key, plain[:32], append(bytes.Clone(salt), theirs...), true)
	if !ok || !stop() {
		_ = ws.Close()
		return nil, errNotDalan
	}
	return &sealedMessages{ws: ws, keys: keys}, nil
}

// cdnGreeting is a visitor that came through a CDN and knows the secret of a guest.
type cdnGreeting struct {
	guest       *httpsGuest
	salt, plain []byte
}

// greetedBy finds the guest a request through a CDN is for. A request that comes a second time is a stranger's.
func (d *httpsDoor) greetedBy(r *http.Request) *cdnGreeting {
	cookie, err := r.Cookie(cookieName)
	if err != nil || !websocket.IsWebSocketUpgrade(r) {
		return nil
	}
	token, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil {
		return nil
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, g := range d.guests {
		if g.joinCDN == nil {
			continue
		}
		if salt, plain, ok := openGreeting(g.secret, token, nil, cdnHello); ok && len(plain) == 32+helloSize && d.salts.fresh(salt) {
			return &cdnGreeting{g, salt, plain}
		}
	}
	return nil
}

func (g *cdnGreeting) serve(w http.ResponseWriter, r *http.Request) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return
	}
	salt := newSalt()
	keys, ok := sessionKeys(g.guest.secret, key, g.plain[:32], append(bytes.Clone(g.salt), salt...), false)
	if !ok {
		serveSite(w, r)
		return
	}
	up := websocket.Upgrader{ReadBufferSize: batchBytes, WriteBufferSize: batchBytes, CheckOrigin: func(*http.Request) bool { return true }}
	ws, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(cdnMessage)
	attach, status := g.guest.joinCDN(readHelloBytes(g.plain[32:])), byte(statusJoined)
	if attach == nil {
		status = statusGone
	}
	answer := sealGreeting(g.guest.secret, salt, g.salt, cdnAnswer, append(key.PublicKey().Bytes(), status))
	if err := ws.WriteMessage(websocket.BinaryMessage, answer); err != nil || attach == nil {
		_ = ws.Close()
		return
	}
	attach(&sealedMessages{ws: ws, keys: keys})
}
