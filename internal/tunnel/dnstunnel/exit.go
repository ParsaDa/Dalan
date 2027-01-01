package dnstunnel

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"masterdnsvpn-go/embed"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/net2share/vaydns/noise"
	vayserver "github.com/net2share/vaydns/server"
)

const (
	queueLen   = 4096
	dialRelay  = 10 * time.Second
	tcpPatient = 15 * time.Second
	// maxTCPConns limits the resolvers that ask over TCP at a time.
	maxTCPConns = 512
)

// door is port 53 of a server: it hands every query to the tunnel whose domain it is for.
type door struct {
	udp []*net.UDPConn
	tcp []net.Listener

	mu    sync.RWMutex
	exits map[string]*exit // by domain

	busy sync.WaitGroup
	stop context.CancelFunc
}

// openDoor listens on addr. On port 53 of every address, a local resolver such as that of systemd often holds
// a loopback address; then each other address of the server is opened by itself.
func openDoor(addr string) (*door, error) {
	d := &door{exits: map[string]*exit{}}
	err := d.listen(addr)
	host, port, _ := net.SplitHostPort(addr)
	if errors.Is(err, syscall.EADDRINUSE) && host == "" {
		err = d.listenEach(port, err)
	}
	if err != nil {
		d.closeSockets()
		return nil, fmt.Errorf("port %s cannot be opened: %w", port, explainBusy(err))
	}
	ctx, stop := context.WithCancel(context.Background())
	d.stop = stop
	for _, c := range d.udp {
		d.busy.Go(func() { d.readUDP(c) })
	}
	for _, l := range d.tcp {
		d.busy.Go(func() { d.acceptTCP(ctx, l) })
	}
	return d, nil
}

// CheckPort says why the exit of a DNS tunnel could not open port 53 here, nil when it can.
func CheckPort() error {
	d, err := openDoor(":53")
	if err != nil {
		return err
	}
	d.Close()
	return nil
}

func explainBusy(err error) error {
	if errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("another DNS program on this server uses it; stop that program first (%w)", err)
	}
	return err
}

func (d *door) listen(addr string) error {
	a, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return err
	}
	c, err := net.ListenUDP("udp", a)
	if err != nil {
		return err
	}
	_ = c.SetReadBuffer(4 << 20)
	_ = c.SetWriteBuffer(4 << 20)
	d.udp = append(d.udp, c)
	// Few resolvers need TCP, so a program that holds it alone does not keep the tunnel from working.
	if l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", c.LocalAddr().String()); err == nil {
		d.tcp = append(d.tcp, l)
	}
	return nil
}

func (d *door) listenEach(port string, busy error) error {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || !n.IP.IsGlobalUnicast() {
			continue
		}
		if err := d.listen(net.JoinHostPort(n.IP.String(), port)); err != nil {
			busy = err
		}
	}
	if len(d.udp) == 0 {
		return busy
	}
	return nil
}

func (d *door) closeSockets() {
	for _, c := range d.udp {
		c.Close()
	}
	for _, l := range d.tcp {
		l.Close()
	}
}

func (d *door) Close() {
	d.stop()
	d.closeSockets()
	d.busy.Wait()
}

func (d *door) set(e *exit, on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, domain := range e.cfg.domains() {
		if on {
			d.exits[domain] = e
		} else if d.exits[domain] == e {
			delete(d.exits, domain)
		}
	}
}

// find gives the tunnel of a query and the domain it is for.
func (d *door) find(query []byte) (*exit, string) {
	name := questionName(query)
	d.mu.RLock()
	defer d.mu.RUnlock()
	for name != "" {
		if e := d.exits[name]; e != nil {
			return e, name
		}
		_, name, _ = strings.Cut(name, ".")
	}
	return nil, ""
}

// questionName reads the name of the first question in lower case, empty when there is none.
func questionName(query []byte) string {
	if len(query) < 17 || query[2]&0x80 != 0 || binary.BigEndian.Uint16(query[4:]) == 0 {
		return ""
	}
	var name []byte
	for rest := query[12:]; ; {
		n := int(rest[0])
		if n == 0 {
			break
		}
		if n > 63 || len(rest) < n+2 || len(name) > 255 {
			return ""
		}
		name = append(append(name, rest[1:n+1]...), '.')
		rest = rest[n+1:]
	}
	return string(bytes.ToLower(bytes.TrimSuffix(name, []byte("."))))
}

func (d *door) readUDP(c *net.UDPConn) {
	buf := make([]byte, 65535)
	for {
		n, addr, err := c.ReadFromUDP(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			continue
		}
		e, domain := d.find(buf[:n])
		if e == nil {
			continue
		}
		e.take(packet{bytes.Clone(buf[:n]), addr, c}, domain)
	}
}

func (d *door) acceptTCP(ctx context.Context, l net.Listener) {
	slots := make(chan struct{}, maxTCPConns)
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(50 * time.Millisecond)
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			c.Close()
			continue
		}
		go func() {
			defer func() { <-slots }()
			d.serveTCP(ctx, c)
		}()
	}
}

// serveTCP reads the first query of a resolver to learn whose it is; VayDNS gets the connection then.
func (d *door) serveTCP(ctx context.Context, c net.Conn) {
	_ = c.SetReadDeadline(time.Now().Add(tcpPatient))
	head := make([]byte, 2)
	if _, err := io.ReadFull(c, head); err != nil {
		c.Close()
		return
	}
	query := make([]byte, binary.BigEndian.Uint16(head))
	if _, err := io.ReadFull(c, query); err != nil {
		c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	e, domain := d.find(query)
	if e == nil {
		c.Close()
		return
	}
	if r := answerProbe(e.cfg.Secret, domain, query); r != nil {
		_, _ = c.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(r))), r...))
		c.Close()
		return
	}
	if domain != e.cfg.VayDomain {
		c.Close()
		return
	}
	done := make(chan struct{})
	conn := &replayConn{Conn: c, first: append(head, query...), closed: done}
	select {
	case e.vayTCP <- conn:
		select {
		case <-done:
		case <-ctx.Done():
			c.Close()
		}
	case <-e.ctx.Done():
		c.Close()
	}
}

// replayConn gives back the bytes that were read to find the owner of a connection.
type replayConn struct {
	net.Conn
	first  []byte
	once   sync.Once
	closed chan struct{}
}

func (c *replayConn) Read(p []byte) (int, error) {
	if len(c.first) > 0 {
		n := copy(p, c.first)
		c.first = c.first[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}

func (c *replayConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

type packet struct {
	data []byte
	addr *net.UDPAddr
	from *net.UDPConn
}

// exit answers the queries of one tunnel.
type exit struct {
	cfg    Config
	ctx    context.Context
	stop   context.CancelFunc
	busy   sync.WaitGroup
	vay    *vayConn
	vayTCP chan net.Conn
	master chan packet
	probes chan packet
	// queries and lastQuery show on the page whether the domains lead here.
	queries   atomic.Int64
	lastQuery atomic.Int64
	streams   atomic.Int64
	relay     string
}

func startExit(ctx context.Context, cfg Config) (*exit, error) {
	ctx, stop := context.WithCancel(ctx)
	e := &exit{
		cfg: cfg, ctx: ctx, stop: stop, relay: cfg.Relay,
		vayTCP: make(chan net.Conn), master: make(chan packet, queueLen), probes: make(chan packet, 256),
	}
	e.vay = &vayConn{in: make(chan packet, queueLen), done: ctx.Done()}
	fail := func(err error) (*exit, error) {
		stop()
		e.busy.Wait()
		return nil, err
	}
	if cfg.VayDomain != "" {
		vayserver.Quiet()
		e.busy.Go(func() { e.runVay() })
	}
	if cfg.MasterDomain != "" {
		if err := e.startMaster(); err != nil {
			return fail(err)
		}
	}
	e.busy.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case p := <-e.probes:
				_, domain := splitDomain(p.data, cfg.domains())
				if r := answerProbe(cfg.Secret, domain, p.data); r != nil {
					_, _ = p.from.WriteToUDP(r, p.addr)
				}
			}
		}
	})
	return e, nil
}

func splitDomain(query []byte, domains []string) (string, string) {
	name := questionName(query)
	for _, d := range domains {
		if inside(name, d) {
			return name, d
		}
	}
	return name, ""
}

func (e *exit) Close() {
	e.stop()
	e.busy.Wait()
}

// take queues a query for its engine. A full queue drops it, as a busy line would.
func (e *exit) take(p packet, domain string) {
	e.queries.Add(1)
	e.lastQuery.Store(time.Now().Unix())
	to := e.master
	switch {
	case strings.EqualFold(string(p.data[13:15]), probePrefix):
		to = e.probes
	case domain == e.cfg.VayDomain:
		to = e.vay.in
	}
	select {
	case to <- p:
	default:
	}
}

func (e *exit) runVay() {
	for e.ctx.Err() == nil {
		err := vayserver.Serve(vayserver.Settings{
			PrivKey: derive(e.cfg.Secret, "noise"), Domains: []string{e.cfg.VayDomain}, Upstream: e.relay,
			Conn: e.vay, Listener: &chanListener{e.vayTCP, e.ctx, e.vay},
		})
		if e.ctx.Err() == nil {
			slog.Warn("dnstunnel: VayDNS stopped", "tunnel", e.cfg.Name, "error", err)
			wait(e.ctx, time.Second)
		}
	}
}

func (e *exit) startMaster() error {
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	srv, err := embed.NewServer(masterKey(e.cfg.Secret), embed.Settings{
		"DOMAIN": []string{e.cfg.MasterDomain}, "DATA_ENCRYPTION_METHOD": 1, "LOG_LEVEL": "ERROR",
		"FORWARD_IP": "127.0.0.1", "FORWARD_PORT": l.Addr().(*net.TCPAddr).Port,
	})
	if err != nil {
		l.Close()
		return err
	}
	e.busy.Go(func() { srv.Run(e.ctx) })
	for range masterWorkers {
		e.busy.Go(func() {
			for {
				select {
				case <-e.ctx.Done():
					return
				case p := <-e.master:
					if r := srv.Handle(p.data); len(r) > 0 {
						_, _ = p.from.WriteToUDP(r, p.addr)
					}
				}
			}
		})
	}
	e.busy.Go(func() {
		<-e.ctx.Done()
		l.Close()
	})
	e.busy.Go(func() {
		for {
			c, err := l.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err == nil {
				go e.unwrap(c)
			}
		}
	})
	return nil
}

const masterWorkers = 8

// unwrap takes the Noise layer off a stream of MasterDNS, whose own hiding is weak, and hands it to the relay.
func (e *exit) unwrap(c net.Conn) {
	defer c.Close()
	defer context.AfterFunc(e.ctx, func() { c.Close() })()
	_ = c.SetDeadline(time.Now().Add(handshakeTimeout))
	inner, err := noise.NewServer(c, derive(e.cfg.Secret, "noise"))
	if err != nil {
		return
	}
	_ = c.SetDeadline(time.Time{})
	up, err := (&net.Dialer{Timeout: dialRelay}).DialContext(e.ctx, "tcp", e.relay)
	if err != nil {
		return
	}
	defer up.Close()
	e.streams.Add(1)
	defer e.streams.Add(-1)
	join(up, inner, nil, nil)
}

// vayConn is the socket that VayDNS sees: the queries of its domain, and answers through the real one.
type vayConn struct {
	in   chan packet
	done <-chan struct{}
}

func (c *vayConn) ReadFrom(p []byte) (int, net.Addr, error) {
	select {
	case <-c.done:
		return 0, nil, net.ErrClosed
	case q := <-c.in:
		return copy(p, q.data), vayAddr{q.addr, q.from}, nil
	}
}

// vayAddr remembers which socket a query came through, for servers that have one for each of their addresses.
type vayAddr struct {
	*net.UDPAddr
	from *net.UDPConn
}

func (c *vayConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	a, ok := addr.(vayAddr)
	if !ok {
		return 0, errors.New("unknown address " + addr.String())
	}
	return a.from.WriteToUDP(p, a.UDPAddr)
}

func (c *vayConn) Close() error                     { return nil }
func (c *vayConn) LocalAddr() net.Addr              { return &net.UDPAddr{Port: 53} }
func (c *vayConn) SetDeadline(time.Time) error      { return nil }
func (c *vayConn) SetReadDeadline(time.Time) error  { return nil }
func (c *vayConn) SetWriteDeadline(time.Time) error { return nil }

type chanListener struct {
	in   chan net.Conn
	ctx  context.Context
	conn net.PacketConn
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.in:
		return c, nil
	case <-l.ctx.Done():
		return nil, net.ErrClosed
	}
}
func (l *chanListener) Close() error   { return nil }
func (l *chanListener) Addr() net.Addr { return &net.TCPAddr{Port: 53} }

func wait(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
