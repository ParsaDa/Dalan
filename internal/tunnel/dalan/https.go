package dalan

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // the WebSocket handshake is defined with SHA-1
	"crypto/sha256"
	stdtls "crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"slices"
	"time"

	utls "github.com/refraction-networking/utls"
)

const (
	exporterLabel = "EXPORTER-dalan-tunnel"
	cookieName    = "sid"
	proofHeader   = "X-Request-Id"
)

var (
	errOldTLS      = errors.New("the other end speaks TLS older than 1.3")
	errSessionGone = errors.New("the other end no longer knows this session")
	errNotDalan    = errors.New("the address answers, but not as the other end of this tunnel: check the port and that both ends share one setup")
)

// hello says which session a new connection joins. First is set until the session had a path, and Probe for a
// connection that only tests its way.
type hello struct {
	Session [16]byte
	Path    uint32
	First   bool
	Probe   bool
	Load    bool // asks for no session, only to have data sent there and back; known since 0.8.4
}

func (h hello) bytes() []byte {
	b := binary.BigEndian.AppendUint32(h.Session[:], h.Path)
	switch {
	case h.First:
		return append(b, 1)
	case h.Probe:
		return append(b, 2)
	case h.Load:
		return append(b, 3)
	}
	return append(b, 0)
}

const helloSize = 16 + 4 + 1

func readHelloBytes(b []byte) hello {
	return hello{Session: [16]byte(b), Path: binary.BigEndian.Uint32(b[16:]), First: b[20] == 1, Probe: b[20] == 2, Load: b[20] == 3}
}

// proof binds a message to the shared secret and to this one TLS connection, so nobody can use it on another.
func proof(secret string, exported []byte, who string, msg []byte) []byte {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(who))
	m.Write(exported)
	m.Write(msg)
	return m.Sum(nil)
}

// buffered is a connection whose first bytes were read already with the HTTP answer.
type buffered struct {
	net.Conn
	r *bufio.Reader
}

func (b buffered) Read(p []byte) (int, error) { return b.r.Read(p) }

func acceptKey(key string) string {
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")) //nolint:gosec // RFC 6455
	return base64.StdEncoding.EncodeToString(sum[:])
}

// chromeTLS greets like Chrome opening a WebSocket. The certificate is not checked here: the proofs both ends
// exchange cover the TLS keys, so an address in the middle cannot pass them on.
func chromeTLS(ctx context.Context, raw net.Conn, domain string, least uint16) (*utls.UConn, error) {
	conf := &utls.Config{ServerName: domain, InsecureSkipVerify: true, MinVersion: least} //nolint:gosec // see above
	c := utls.UClient(raw, conf, utls.HelloChrome_Auto)
	if err := c.BuildHandshakeState(); err != nil {
		return nil, err
	}
	c.Extensions = slices.DeleteFunc(c.Extensions, func(e utls.TLSExtension) bool {
		_, h2Only := e.(*utls.ApplicationSettingsExtensionNew)
		return h2Only
	})
	for _, e := range c.Extensions {
		if alpn, ok := e.(*utls.ALPNExtension); ok {
			alpn.AlpnProtocols = []string{"http/1.1"}
		}
	}
	if err := c.BuildHandshakeState(); err != nil {
		return nil, err
	}
	if err := c.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	if c.ConnectionState().Version < least {
		return nil, errOldTLS
	}
	// Chrome offers renegotiation for TLS 1.2, and while it is on utls withholds the keys the proofs need.
	conf.Renegotiation = utls.RenegotiateNever
	return c, nil
}

func dialHTTPS(ctx context.Context, addr, domain, secret string, h hello) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, handshakeWait)
	defer cancel()
	raw, err := (&net.Dialer{Control: tuneSocket}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	conn, err := joinHTTPS(ctx, raw, domain, secret, h)
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	return conn, nil
}

func joinHTTPS(ctx context.Context, raw net.Conn, domain, secret string, h hello) (net.Conn, error) {
	stop := context.AfterFunc(ctx, func() { _ = raw.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	c, err := chromeTLS(ctx, raw, domain, utls.VersionTLS13)
	if err != nil {
		return nil, fmt.Errorf("TLS with %s: %w", domain, err)
	}
	state := c.ConnectionState()
	exported, err := state.ExportKeyingMaterial(exporterLabel, nil, 32)
	if err != nil {
		return nil, err
	}
	msg := h.bytes()
	token := append(msg, proof(secret, exported, "dialer", msg)...)
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	req := "GET /ws HTTP/1.1\r\nHost: " + domain + "\r\nConnection: Upgrade\r\nPragma: no-cache\r\nCache-Control: no-cache\r\n" +
		"User-Agent: " + userAgent + "\r\n" +
		"Upgrade: websocket\r\nOrigin: https://" + domain + "\r\nSec-WebSocket-Version: 13\r\n" +
		"Accept-Encoding: gzip, deflate, br, zstd\r\nCookie: " + cookieName + "=" + base64.RawURLEncoding.EncodeToString(token) +
		"\r\nSec-WebSocket-Key: " + base64.StdEncoding.EncodeToString(key) + "\r\n\r\n"
	if _, err := io.WriteString(c, req); err != nil {
		return nil, err
	}
	r := bufio.NewReader(c)
	res, err := http.ReadResponse(r, nil)
	if err != nil {
		return nil, err
	}
	_ = res.Body.Close()
	got, _ := base64.RawURLEncoding.DecodeString(res.Header.Get(proofHeader))
	if !hmac.Equal(got, proof(secret, exported, "listener", msg)) {
		return nil, errNotDalan
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		return nil, errSessionGone
	}
	if !stop() {
		return nil, ctx.Err()
	}
	return buffered{c, r}, nil
}

// readToken returns the hello of a request with the proof beside it, which find checks.
func readToken(r *http.Request) (msg, mac, exported []byte, ok bool) {
	cookie, err := r.Cookie(cookieName)
	if err != nil || r.TLS == nil {
		return nil, nil, nil, false
	}
	token, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(token) != helloSize+sha256.Size {
		return nil, nil, nil, false
	}
	exported, err = r.TLS.ExportKeyingMaterial(exporterLabel, nil, 32)
	return token[:helloSize], token[helloSize:], exported, err == nil
}

// newHTTPSServer answers visitors with a site and the other end of a tunnel with a path.
func newHTTPSServer(tlsConfig *stdtls.Config, door *httpsDoor) *http.Server {
	handler := func(w http.ResponseWriter, r *http.Request) {
		var guest *httpsGuest
		msg, mac, exported, ok := readToken(r)
		if ok {
			guest = door.find(msg, mac, exported)
		}
		if guest == nil {
			if g := door.greetedBy(r); g != nil {
				g.serve(w, r)
				return
			}
		}
		hijacker, canHijack := w.(http.Hijacker)
		if guest == nil || !canHijack {
			serveSite(w, r)
			return
		}
		answer := base64.RawURLEncoding.EncodeToString(proof(guest.secret, exported, "listener", msg))
		attach := guest.join(readHelloBytes(msg))
		if attach == nil {
			w.Header().Set(proofHeader, answer)
			w.WriteHeader(http.StatusGone)
			return
		}
		conn, rw, err := hijacker.Hijack()
		if err != nil {
			return
		}
		_ = conn.SetDeadline(time.Time{})
		_, err = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+
			acceptKey(r.Header.Get("Sec-WebSocket-Key"))+"\r\n"+proofHeader+": "+answer+"\r\n\r\n")
		if err != nil {
			_ = conn.Close()
			return
		}
		attach(buffered{conn, rw.Reader})
	}
	return &http.Server{
		Handler: http.HandlerFunc(handler), TLSConfig: tlsConfig, ReadHeaderTimeout: handshakeWait, IdleTimeout: time.Minute,
		ErrorLog: log.New(io.Discard, "", 0),
	}
}
