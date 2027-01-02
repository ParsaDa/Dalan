package dalan

import (
	"context"
	"crypto/hmac"
	stdtls "crypto/tls"
	"io"
	"net"
	"net/http"
	"slices"
	"sync"
	"time"
)

// doors are the listeners the tunnels of one process share. Each tunnel is told apart by its secret, so several
// can listen on one HTTPS port, one range of UDP ports and ping.
type doors struct {
	mu      sync.Mutex
	https   map[string]*httpsDoor
	packets map[string]*packetDoor
}

func newDoors() *doors {
	return &doors{https: map[string]*httpsDoor{}, packets: map[string]*packetDoor{}}
}

// httpsGuest is one tunnel at an HTTPS port. join returns nil when it does not know the session.
type httpsGuest struct {
	secret, domain string
	conf           *stdtls.Config
	join           func(hello) func(net.Conn)           // nil when only a CDN may come in here
	joinCDN        func(hello) func(io.ReadWriteCloser) // nil without a CDN
}

type httpsDoor struct {
	srv    *http.Server
	mu     sync.RWMutex
	guests []*httpsGuest
	salts  seenSalts
}

// enterHTTPS adds a guest to the port at addr, which opens with its first guest and closes with its last.
func (d *doors) enterHTTPS(addr string, g *httpsGuest) (leave func(), err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	door := d.https[addr]
	if door == nil {
		l, err := (&net.ListenConfig{Control: tuneSocket}).Listen(context.Background(), "tcp", addr)
		if err != nil {
			return nil, err
		}
		door = &httpsDoor{}
		door.srv = newHTTPSServer(&stdtls.Config{GetConfigForClient: door.conf}, door)
		d.https[addr] = door
		go func() { _ = door.srv.ServeTLS(l, "", "") }()
	}
	door.mu.Lock()
	door.guests = append(door.guests, g)
	door.mu.Unlock()
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		door.mu.Lock()
		door.guests = slices.DeleteFunc(door.guests, func(x *httpsGuest) bool { return x == g })
		empty := len(door.guests) == 0
		door.mu.Unlock()
		if empty {
			_ = door.srv.Close()
			delete(d.https, addr)
		}
	}, nil
}

// conf gives the certificate of the guest whose domain was asked for; a visitor who names none gets the first.
func (d *httpsDoor) conf(ask *stdtls.ClientHelloInfo) (*stdtls.Config, error) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, g := range d.guests {
		if g.domain != "" && g.domain == ask.ServerName {
			return g.conf, nil
		}
	}
	if len(d.guests) == 0 {
		return nil, net.ErrClosed
	}
	return d.guests[0].conf, nil
}

func (d *httpsDoor) find(msg, mac, exported []byte) *httpsGuest {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, g := range d.guests {
		if g.join != nil && hmac.Equal(mac, proof(g.secret, exported, "dialer", msg)) {
			return g
		}
	}
	return nil
}

type packetDoor struct {
	*answerer
	stop   context.CancelFunc
	guests int
}

// enterPackets adds a guest to a range of UDP ports or to ping, whichever open opens; key names it.
func (d *doors) enterPackets(key string, open func(context.Context, taker) (wires, error), g *greeter) (leave func(), err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	door := d.packets[key]
	if door == nil {
		ctx, stop := context.WithCancel(context.Background())
		a, err := newAnswerer(func(take taker) (wires, error) { return open(ctx, take) })
		if err != nil {
			stop()
			return nil, err
		}
		door = &packetDoor{answerer: a, stop: stop}
		d.packets[key] = door
	}
	door.enter(g)
	door.guests++
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		door.leave(g)
		if door.guests--; door.guests == 0 {
			door.stop()
			door.own.Close()
			delete(d.packets, key)
		}
	}, nil
}

// handshakeWait bounds how long a stranger may take to say what it wants.
const handshakeWait = 10 * time.Second
